package store

import (
	"context"
	"errors"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #331: release_address is an absolute https:// URL with a host, with
// no userinfo, query or fragment; admin_approval_address is one bare
// name@domain address. Validation applies on SetSetting only.
func TestSetSettingAddressFormats(t *testing.T) {
	refused := []struct {
		name  string
		key   SettingKey
		value string
	}{
		{"release http scheme", SettingReleaseAddress, "http://example.com/releases"},
		{"release ftp scheme", SettingReleaseAddress, "ftp://example.com/releases"},
		{"release no scheme", SettingReleaseAddress, "example.com/releases"},
		{"release chat channel", SettingReleaseAddress, "#releases"},
		{"release email", SettingReleaseAddress, "release@example.com"},
		{"release scheme only", SettingReleaseAddress, "https://"},
		{"release no host", SettingReleaseAddress, "https:///releases"},
		{"release userinfo", SettingReleaseAddress, "https://user:pass@example.com/releases"},
		{"release user only", SettingReleaseAddress, "https://user@example.com/releases"},
		{"release query", SettingReleaseAddress, "https://example.com/releases?tag=v1"},
		{"release fragment", SettingReleaseAddress, "https://example.com/releases#latest"},
		{"release empty query marker", SettingReleaseAddress, "https://example.com/releases?"},
		{"release inner space", SettingReleaseAddress, "https://example.com/rele ases"},

		{"approval display name", SettingAdminApprovalAddress, "Ops Team <ops@example.com>"},
		{"approval angle brackets", SettingAdminApprovalAddress, "<ops@example.com>"},
		{"approval list comma", SettingAdminApprovalAddress, "ops@example.com, sec@example.com"},
		{"approval list semicolon", SettingAdminApprovalAddress, "ops@example.com;sec@example.com"},
		{"approval list space", SettingAdminApprovalAddress, "ops@example.com sec@example.com"},
		{"approval no domain", SettingAdminApprovalAddress, "ops"},
		{"approval empty domain", SettingAdminApprovalAddress, "ops@"},
		{"approval empty local part", SettingAdminApprovalAddress, "@example.com"},
		{"approval two at signs", SettingAdminApprovalAddress, "a@b@example.com"},
		{"approval url", SettingAdminApprovalAddress, "https://example.com/ops"},
		{"approval chat channel", SettingAdminApprovalAddress, "#ops"},
		{"approval leading space", SettingAdminApprovalAddress, " ops@example.com"},
	}
	for _, tc := range refused {
		t.Run("refuse "+tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				err := SetSetting(context.Background(), database, tc.key, tc.value, mustParse(t, "2026-01-01T00:00:00Z"))
				if !errors.Is(err, ErrSettingInvalidValue) {
					t.Fatalf("SetSetting(%q, %q) error = %v, want ErrSettingInvalidValue", tc.key, tc.value, err)
				}
				got, gerr := GetSetting(context.Background(), database, tc.key)
				if gerr != nil || got != settingDefs[tc.key].defaultValue {
					t.Errorf("after a refused write GetSetting = %q, %v; want the default", got, gerr)
				}
			})
		})
	}

	accepted := []struct {
		key   SettingKey
		value string
	}{
		{SettingReleaseAddress, "https://github.com/tomlawesome/birdcage/releases"},
		{SettingReleaseAddress, "https://example.com"},
		{SettingReleaseAddress, "https://example.com/"},
		{SettingReleaseAddress, "https://releases.example.com:8443/birdcage/"},
		{SettingReleaseAddress, "https://192.0.2.10/releases"},
		{SettingAdminApprovalAddress, "ops@example.com"},
		{SettingAdminApprovalAddress, "first.last+tag@mail.example.net"},
	}
	for _, tc := range accepted {
		t.Run("accept "+tc.value, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				if err := SetSetting(context.Background(), database, tc.key, tc.value, mustParse(t, "2026-01-01T00:00:00Z")); err != nil {
					t.Fatalf("SetSetting(%q, %q): %v", tc.key, tc.value, err)
				}
				if got, err := GetSetting(context.Background(), database, tc.key); err != nil || got != tc.value {
					t.Errorf("GetSetting(%q) = %q, %v; want %q", tc.key, got, err, tc.value)
				}
			})
		})
	}
}

// Guard (passes today and must keep passing): validation applies on write
// only. A value stored before the rule, written straight into the table,
// still reads back unchanged.
func TestStoredNonConformingAddressesStillRead(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		legacy := map[SettingKey]string{
			SettingReleaseAddress:       "#releases",
			SettingAdminApprovalAddress: "Ops Team <ops@example.com>",
		}
		for k, v := range legacy {
			if _, err := database.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)`, string(k), v, "2026-01-01T00:00:00Z"); err != nil {
				t.Fatalf("seed %s: %v", k, err)
			}
		}
		for k, v := range legacy {
			if got, err := GetSetting(context.Background(), database, k); err != nil || got != v {
				t.Errorf("GetSetting(%q) = %q, %v; want the stored %q", k, got, err, v)
			}
		}
	})
}
