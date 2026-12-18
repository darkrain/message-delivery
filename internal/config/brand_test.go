package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadBrandAssetsAndRejectInvalidIdentity(t *testing.T) {
	raw, err := os.ReadFile("../../message-delivery.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	base, err := filepath.Abs("../../templates")
	if err != nil {
		t.Fatal(err)
	}
	cfg["Templates"].(map[string]any)["BaseDir"] = base
	adapter := cfg["Providers"].(map[string]any)["Email"].(map[string]any)["Adapters"].(map[string]any)["fake-email"].(map[string]any)
	brand := map[string]any{"From": "IAMFREE <no-reply@iamfree24.com>", "HTMLLayoutFile": "email/brands/iamfree.html", "LogoFile": "email/brands/iamfree.png"}
	adapter["DefaultBrand"] = "iamfree"
	adapter["Brands"] = map[string]any{"iamfree": brand}
	path := filepath.Join(t.TempDir(), "config.json")
	load := func() (*Config, error) {
		data, _ := json.Marshal(cfg)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return Load(path)
	}
	loaded, err := load()
	if err != nil {
		t.Fatal(err)
	}
	resolved := loaded.Providers.Email.Adapters["fake-email"]["Brands"].(map[string]any)["iamfree"].(map[string]any)
	if !filepath.IsAbs(resolved["LogoFile"].(string)) || resolved["HTMLLayout"] == "" {
		t.Fatal("unresolved brand assets")
	}
	adapter["DefaultBrand"] = "missing"
	if _, err = load(); err == nil {
		t.Fatal("accepted missing default")
	}
	adapter["DefaultBrand"] = "iamfree"
	brand["From"] = "invalid"
	if _, err = load(); err == nil {
		t.Fatal("accepted invalid sender")
	}
	brand["From"] = "no-reply@iamfree24.com"
	brand["LogoFile"] = "missing.png"
	if _, err = load(); err == nil {
		t.Fatal("accepted missing logo")
	}
}

// Every brand of the platform has its layout and logo in the repository: an
// event of a brand the service cannot dress is refused, and the partner
// programme's first letter is the registration code.
func TestEveryPlatformBrandLoads(t *testing.T) {
	raw, err := os.ReadFile("../../message-delivery.example.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	base, err := filepath.Abs("../../templates")
	if err != nil {
		t.Fatal(err)
	}
	cfg["Templates"].(map[string]any)["BaseDir"] = base
	adapter := cfg["Providers"].(map[string]any)["Email"].(map[string]any)["Adapters"].(map[string]any)["fake-email"].(map[string]any)
	brands := map[string]any{}
	for name, from := range map[string]string{
		"iamfree":   "IAMFREE <no-reply@iamfree24.com>",
		"topmember": "IAM TopMember <no-reply@iamtopmember.com>",
		"affiliate": "IAMFREE Partners <no-reply@iamtopmember-affiliate.com>",
	} {
		brands[name] = map[string]any{"From": from, "HTMLLayoutFile": "email/brands/" + name + ".html", "LogoFile": "email/brands/" + name + ".png"}
	}
	adapter["DefaultBrand"] = "iamfree"
	adapter["Brands"] = brands
	path := filepath.Join(t.TempDir(), "config.json")
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	resolved := loaded.Providers.Email.Adapters["fake-email"]["Brands"].(map[string]any)
	for name := range brands {
		brand, ok := resolved[name].(map[string]any)
		if !ok || brand["HTMLLayout"] == "" || !filepath.IsAbs(brand["LogoFile"].(string)) {
			t.Fatalf("brand %s did not load", name)
		}
	}
}
