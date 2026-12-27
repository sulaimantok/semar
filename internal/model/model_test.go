package model

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sulaimantok/semar/internal/driver/contract"
)

func TestValidateID(t *testing.T) {
	for _, ok := range []string{"a", "os-jkt", "0", "pve-lab-2"} {
		if err := ValidateID("x", ok); err != nil {
			t.Errorf("ValidateID(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-a", "A", "a_b", "a b", string(make([]byte, 64))} {
		if err := ValidateID("x", bad); err == nil {
			t.Errorf("ValidateID(%q) accepted", bad)
		}
	}
}

func TestValidateProviderName(t *testing.T) {
	type testCase struct {
		Name    string `json:"name"`
		Valid   bool   `json:"valid"`
		Trimmed string `json:"trimmed"`
		Reason  string `json:"reason"`
	}
	raw, err := os.ReadFile("../../api/testdata/provider_name_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []testCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	patterns := extractOpenAPIProviderNamePatterns(t, string(spec))
	if len(patterns) != 2 || patterns[0] != patterns[1] {
		t.Fatalf("expected matching ProviderCreate/ProviderUpdate name patterns, got %q", patterns)
	}
	re, err := regexp.Compile(patterns[0])
	if err != nil {
		t.Fatalf("compile OpenAPI pattern: %v", err)
	}

	for _, tc := range cases {
		err := ValidateProviderName(tc.Name)
		if tc.Valid {
			if err != nil {
				t.Errorf("ValidateProviderName(%q) = %v, want nil", tc.Name, err)
			}
			if got := TrimProviderName(tc.Name); got != tc.Trimmed {
				t.Errorf("TrimProviderName(%q) = %q, want %q", tc.Name, got, tc.Trimmed)
			}
			if !re.MatchString(tc.Name) {
				t.Errorf("OpenAPI pattern rejected valid name %q", tc.Name)
			}
			continue
		}
		if err == nil {
			t.Errorf("ValidateProviderName(%q) accepted, want %s error", tc.Name, tc.Reason)
		} else if !strings.Contains(err.Error(), tc.Reason) {
			t.Errorf("ValidateProviderName(%q) = %q, want substring %q", tc.Name, err.Error(), tc.Reason)
		}
		if re.MatchString(tc.Name) {
			t.Errorf("OpenAPI pattern accepted invalid name %q", tc.Name)
		}
	}
}

func extractOpenAPIProviderNamePatterns(t *testing.T, spec string) []string {
	t.Helper()
	var patterns []string
	var schema string
	inName := false
	for _, line := range strings.Split(spec, "\n") {
		switch line {
		case "    ProviderCreate:", "    ProviderUpdate:":
			schema = strings.TrimSuffix(strings.TrimSpace(line), ":")
			inName = false
		case "        name:":
			if schema != "" {
				inName = true
			}
		default:
			if strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "      ") && strings.TrimSpace(line) != "" {
				schema = ""
				inName = false
			} else if strings.HasPrefix(line, "        ") && !strings.HasPrefix(line, "          ") && strings.TrimSpace(line) != "" {
				inName = false
			}
			if inName && strings.HasPrefix(line, "          pattern: ") {
				quoted := strings.TrimPrefix(line, "          pattern: ")
				unquoted, err := strconv.Unquote(quoted)
				if err != nil {
					t.Fatalf("%s name pattern unquote failed: %v", schema, err)
				}
				patterns = append(patterns, unquoted)
			}
		}
	}
	return patterns
}

func TestProviderFingerprintIsNormalised(t *testing.T) {
	a, err := ProviderFingerprint(contract.ProviderProxmox, []string{"https://PVE2.lab:8006/", "https://pve1.lab:8006"}, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ProviderFingerprint(contract.ProviderProxmox, []string{"https://pve1.lab:8006", "https://pve2.lab:8006", "https://pve1.lab:8006/"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if a != b || a != "proxmox://pve1.lab:8006,pve2.lab:8006#" {
		t.Fatalf("fingerprints differ or unexpected: %q vs %q", a, b)
	}

	region1, _ := ProviderFingerprint(contract.ProviderOpenStack, []string{"https://keystone.jkt:5000/v3"}, "RegionOne")
	region2, _ := ProviderFingerprint(contract.ProviderOpenStack, []string{"https://keystone.jkt:5000/v3"}, "RegionTwo")
	if region1 == region2 {
		t.Fatal("regions of one Keystone must be different providers")
	}
}

func TestProviderFingerprintRejectsBadEndpoints(t *testing.T) {
	for _, eps := range [][]string{nil, {""}, {"keystone.jkt:5000"}, {"ftp://x"}, {"https://"}} {
		if _, err := ProviderFingerprint(contract.ProviderOpenStack, eps, ""); err == nil {
			t.Errorf("accepted endpoints %q", eps)
		}
	}
}

func TestValidateCredentialScope(t *testing.T) {
	ok := map[CredentialPurpose][]string{
		PurposeDiscovery: {"provider"},
		PurposeMutate:    {"project:0a1b2c", "pool:payment"},
		PurposeCAPI:      {"project:payment"},
		PurposeCluster:   {"cluster:prod-1"},
	}
	for purpose, scopes := range ok {
		for _, s := range scopes {
			if err := ValidateCredentialScope(purpose, s); err != nil {
				t.Errorf("%s/%s rejected: %v", purpose, s, err)
			}
		}
	}
	bad := map[CredentialPurpose][]string{
		PurposeDiscovery: {"project:x", "", "providers"},
		PurposeMutate:    {"provider", "project:", "pool:a b", "cluster:x"},
		PurposeCAPI:      {"pool:x"},
		PurposeCluster:   {"project:x"},
		"root":           {"provider"},
	}
	for purpose, scopes := range bad {
		for _, s := range scopes {
			if err := ValidateCredentialScope(purpose, s); err == nil {
				t.Errorf("%s/%q accepted", purpose, s)
			}
		}
	}
}
