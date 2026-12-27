package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

type memoryProviderStore struct {
	SettingsStore
	providers map[string]model.Provider
}

func (m *memoryProviderStore) GetProvider(_ context.Context, id string) (model.Provider, error) {
	p, ok := m.providers[id]
	if !ok {
		return model.Provider{}, store.ErrNotFound
	}
	return p, nil
}

func (m *memoryProviderStore) CreateProvider(_ context.Context, p model.Provider) (model.Provider, error) {
	m.providers[p.ID] = p
	return p, nil
}

func (m *memoryProviderStore) UpdateProvider(_ context.Context, p model.Provider) (model.Provider, error) {
	m.providers[p.ID] = p
	return p, nil
}

func (m *memoryProviderStore) DeleteProvider(_ context.Context, id string) error {
	if _, ok := m.providers[id]; !ok {
		return store.ErrNotFound
	}
	delete(m.providers, id)
	return nil
}

func TestProviderNameValidationWithoutDB(t *testing.T) {
	st := &memoryProviderStore{providers: map[string]model.Provider{
		"legacy-nl": {
			ID:        "legacy-nl",
			Type:      "fake",
			Name:      "Legacy\r\nProvider",
			Endpoints: []string{"https://legacy.example.com"},
		},
	}}
	s := &server{opts: Options{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings: st,
	}}
	ctx := context.Background()

	badNames := []string{"bad\nname", "bad\rname", "bad\r\nname", "trailing\n", "\rleading", "  \n  "}
	for _, name := range badNames {
		resp, err := s.CreateProvider(ctx, gen.CreateProviderRequestObject{
			Body: &gen.ProviderCreate{
				Id:        "p-new",
				Type:      gen.Fake,
				Name:      name,
				Endpoints: []string{"https://fake.example.com"},
			},
		})
		if err != nil {
			t.Fatalf("CreateProvider(%q) unexpected error: %v", name, err)
		}
		bad, ok := resp.(gen.CreateProviderdefaultApplicationProblemPlusJSONResponse)
		if !ok || bad.StatusCode != http.StatusBadRequest {
			t.Fatalf("CreateProvider(%q) = %#v, want 400 problem", name, resp)
		}
		if bad.Body.Detail == nil || !strings.Contains(*bad.Body.Detail, "newline") {
			t.Fatalf("CreateProvider(%q) detail = %v, want newline error", name, bad.Body.Detail)
		}

		n := name
		uresp, err := s.UpdateProvider(ctx, gen.UpdateProviderRequestObject{
			ProviderId: "legacy-nl",
			Body:       &gen.ProviderUpdate{Name: &n},
		})
		if err != nil {
			t.Fatalf("UpdateProvider(%q) unexpected error: %v", name, err)
		}
		ubad, ok := uresp.(gen.UpdateProviderdefaultApplicationProblemPlusJSONResponse)
		if !ok || ubad.StatusCode != http.StatusBadRequest {
			t.Fatalf("UpdateProvider(%q) = %#v, want 400 problem", name, uresp)
		}
		if ubad.Body.Detail == nil || !strings.Contains(*ubad.Body.Detail, "newline") {
			t.Fatalf("UpdateProvider(%q) detail = %v, want newline error", name, ubad.Body.Detail)
		}
	}

	if _, ok := st.providers["p-new"]; ok {
		t.Fatal("rejected CreateProvider wrote a provider")
	}
	if st.providers["legacy-nl"].Name != "Legacy\r\nProvider" {
		t.Fatalf("rejected UpdateProvider modified legacy name: %q", st.providers["legacy-nl"].Name)
	}

	// Legacy providers containing line breaks must still be removable by ID.
	dresp, err := s.DeleteProvider(ctx, gen.DeleteProviderRequestObject{ProviderId: "legacy-nl"})
	if err != nil {
		t.Fatalf("DeleteProvider(legacy-nl) unexpected error: %v", err)
	}
	if _, ok := dresp.(gen.DeleteProvider204Response); !ok {
		t.Fatalf("DeleteProvider(legacy-nl) = %#v, want 204", dresp)
	}
	if _, ok := st.providers["legacy-nl"]; ok {
		t.Fatal("DeleteProvider did not remove legacy provider")
	}
}
