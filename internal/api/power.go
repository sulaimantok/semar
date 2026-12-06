package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/registry"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

// PowerDriverFactory builds a driver for executing VM power actions in vmScope.
type PowerDriverFactory func(ctx context.Context, p model.Provider, vmScope string) (contract.CloudDriver, error)

func (s *server) PowerVM(ctx context.Context, req gen.PowerVMRequestObject) (gen.PowerVMResponseObject, error) {
	instance := "/api/v1/vms/" + req.Id + "/power"
	var action contract.PowerAction
	auditAction := "vm.power"
	if req.Body != nil {
		action = contract.PowerAction(req.Body.Action)
		if action.Valid() {
			auditAction = "vm.power." + string(action)
		}
	}

	var out gen.VMPowerResult
	err := s.audited(ctx, auditAction, "vm/"+req.Id, func() (err error) {
		out, err = s.powerVM(ctx, req, action)
		return err
	})
	if err != nil {
		code, p := s.problemFor(ctx, instance, err)
		return gen.PowerVMdefaultApplicationProblemPlusJSONResponse{StatusCode: code, Body: p}, nil
	}
	return gen.PowerVM200JSONResponse(out), nil
}

func (s *server) powerVM(ctx context.Context, req gen.PowerVMRequestObject, action contract.PowerAction) (gen.VMPowerResult, error) {
	if s.opts.Inventory == nil || s.opts.Settings == nil || s.opts.PowerDrivers == nil {
		return gen.VMPowerResult{}, &apiError{status: http.StatusServiceUnavailable, detail: "vm power operations are not configured"}
	}
	p := auth.PrincipalFrom(ctx)
	if p == nil {
		return gen.VMPowerResult{}, &apiError{status: http.StatusUnauthorized, detail: "authentication required"}
	}
	if strings.TrimSpace(req.Id) == "" || len(req.Id) > 320 {
		return gen.VMPowerResult{}, badRequest("invalid vm identifier")
	}

	vm, err := s.resolveVM(ctx, p, req.Id)
	if err != nil {
		return gen.VMPowerResult{}, err
	}
	if !p.Can(auth.PermVMPower, vm.ProjectID, vm.ProviderID) {
		return gen.VMPowerResult{}, &apiError{
			status: http.StatusForbidden,
			detail: "vm power operations require an Admin or Operator role for this VM",
		}
	}
	if req.Body == nil || !action.Valid() {
		return gen.VMPowerResult{}, badRequest("action must be start, stop, or reboot")
	}
	if vm.OrphanedAt != nil {
		return gen.VMPowerResult{}, &apiError{status: http.StatusConflict, detail: "the VM is no longer reported by its provider"}
	}

	provider, err := s.opts.Settings.GetProvider(ctx, vm.ProviderID)
	if err != nil {
		return gen.VMPowerResult{}, err
	}

	d, err := s.opts.PowerDrivers(ctx, provider, vm.ExternalScope)
	switch {
	case errors.Is(err, contract.ErrPowerUnsupported), errors.Is(err, registry.ErrNotImplemented):
		return gen.VMPowerResult{}, &apiError{status: http.StatusNotImplemented, detail: "provider does not support VM power operations"}
	case errors.Is(err, registry.ErrCredentialUnreadable):
		s.opts.Logger.ErrorContext(ctx, "provider credential cannot be decrypted", slog.String("provider", provider.ID), slog.Any("error", err))
		return gen.VMPowerResult{}, &apiError{
			status: http.StatusServiceUnavailable,
			detail: "the stored credential cannot be decrypted with the configured SEMAR_KEK; see the key rotation runbook",
		}
	case errors.Is(err, registry.ErrNoCredential):
		return gen.VMPowerResult{}, &apiError{status: http.StatusUnprocessableEntity, detail: "store a usable credential for this provider first"}
	case errors.Is(err, contract.ErrUnauthorized):
		return gen.VMPowerResult{}, &apiError{status: http.StatusUnprocessableEntity, detail: "the credential is incomplete for this provider type"}
	case err != nil:
		return gen.VMPowerResult{}, err
	}

	pd, ok := contract.SupportsPower(d)
	if !ok {
		return gen.VMPowerResult{}, &apiError{status: http.StatusNotImplemented, detail: "provider does not support VM power operations"}
	}

	pctx, cancel := context.WithTimeout(ctx, s.opts.PowerTimeout)
	defer cancel()
	res, err := pd.PowerAction(pctx, vm.ExternalID, action)
	if err != nil {
		return gen.VMPowerResult{}, s.classifyPowerError(ctx, vm, action, err)
	}

	return gen.VMPowerResult{
		ProviderId: vm.ProviderID,
		ExternalId: vm.ExternalID,
		Action:     gen.PowerAction(action),
		Status:     string(res.Status),
		Changed:    res.Changed,
		UpdatedAt:  res.UpdatedAt,
	}, nil
}

func (s *server) resolveVM(ctx context.Context, p *auth.Principal, id string) (store.Resource, error) {
	vis := visibilityFor(p, store.KindVM)
	if providerID, externalID, ok := strings.Cut(id, ":"); ok {
		if providerID == "" || externalID == "" {
			return store.Resource{}, badRequest("invalid vm identifier")
		}
		return s.opts.Inventory.GetResource(ctx, providerID, store.KindVM, externalID, vis)
	}

	var matches []store.Resource
	var afterProvider, afterExternal string
	for {
		page, err := s.opts.Inventory.ListResources(ctx, store.ResourceFilter{
			Kind:            store.KindVM,
			Visibility:      vis,
			IncludeOrphaned: true,
			AfterProvider:   afterProvider,
			AfterExternalID: afterExternal,
			Limit:           maxPageSize,
		})
		if err != nil {
			return store.Resource{}, err
		}
		for _, r := range page {
			if r.ExternalID == id {
				matches = append(matches, r)
				if len(matches) > 1 {
					return store.Resource{}, &apiError{
						status: http.StatusConflict,
						detail: "vm id matches multiple providers; specify <providerId>:<externalId>",
					}
				}
			}
		}
		if len(page) < maxPageSize {
			break
		}
		last := page[len(page)-1]
		afterProvider, afterExternal = last.ProviderID, last.ExternalID
	}
	if len(matches) == 0 {
		return store.Resource{}, store.ErrNotFound
	}
	return matches[0], nil
}

func (s *server) classifyPowerError(ctx context.Context, vm store.Resource, action contract.PowerAction, err error) error {
	s.opts.Logger.WarnContext(ctx, "vm power action failed",
		slog.String("provider", vm.ProviderID),
		slog.String("vm", vm.ExternalID),
		slog.String("action", string(action)),
		slog.Any("error", err),
		slog.String("request_id", RequestIDFrom(ctx)),
	)
	switch {
	case errors.Is(err, contract.ErrPowerUnsupported):
		return &apiError{status: http.StatusNotImplemented, detail: "provider does not support VM power operations"}
	case errors.Is(err, contract.ErrInvalidPowerAction):
		return badRequest("action must be start, stop, or reboot")
	case errors.Is(err, contract.ErrInvalidVMState):
		return &apiError{status: http.StatusConflict, detail: "the VM is not in a valid state for this power action"}
	case errors.Is(err, contract.ErrNotFound):
		return &apiError{status: http.StatusNotFound, detail: "the VM was not found on its provider"}
	case errors.Is(err, context.DeadlineExceeded):
		return &apiError{status: http.StatusGatewayTimeout, detail: "the provider did not answer in time"}
	case errors.Is(err, contract.ErrUnauthorized):
		return &apiError{status: http.StatusBadGateway, detail: "the provider refused the credentials"}
	case errors.Is(err, contract.ErrRateLimited):
		return &apiError{status: http.StatusBadGateway, detail: "the provider is rate limiting requests; try again later"}
	default:
		return &apiError{status: http.StatusBadGateway, detail: "the provider failed to execute the power action"}
	}
}
