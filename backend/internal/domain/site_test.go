package domain

import "testing"

func TestNewSiteNormalizesBaseURLAndDefaultsStatus(t *testing.T) {
	t.Parallel()

	site, err := NewSite(CreateSiteInput{
		Name:       "Local",
		BaseURL:    " http://localhost:3000/ ",
		AdminToken: "secret",
		Role:       "local",
	})
	if err != nil {
		t.Fatalf("NewSite returned error: %v", err)
	}

	if site.Name != "Local" || site.BaseURL != "http://localhost:3000" || site.Status != SiteStatusActive {
		t.Fatalf("unexpected site: %+v", site)
	}
	if site.AdminToken != "secret" {
		t.Fatal("admin token was not preserved for storage layer")
	}
}

func TestNewSiteRejectsMissingBaseURL(t *testing.T) {
	t.Parallel()

	_, err := NewSite(CreateSiteInput{Name: "Local", AdminToken: "secret"})
	if err == nil {
		t.Fatal("NewSite error = nil, want validation error")
	}
}

func TestNewLocalSiteNormalizesBaseURLAndRequiresToken(t *testing.T) {
	t.Parallel()

	site, err := NewLocalSite(LocalSiteInput{
		Name:       " Production ",
		BaseURL:    " https://local.example.com/ ",
		AdminToken: " local-secret ",
	})
	if err != nil {
		t.Fatalf("NewLocalSite returned error: %v", err)
	}

	if site.Name != "Production" || site.BaseURL != "https://local.example.com" {
		t.Fatalf("unexpected local site: %+v", site)
	}
	if site.AdminToken != "local-secret" || site.Status != SiteStatusActive {
		t.Fatalf("unexpected token/status: %+v", site)
	}
}

func TestNewLocalSiteRejectsMissingAdminToken(t *testing.T) {
	t.Parallel()

	_, err := NewLocalSite(LocalSiteInput{Name: "Local", BaseURL: "http://localhost:3000"})
	if err == nil {
		t.Fatal("NewLocalSite error = nil, want validation error")
	}
}

func TestNewUpstreamSiteDefaultsSyncSettings(t *testing.T) {
	t.Parallel()

	site, err := NewUpstreamSite(UpstreamSiteInput{
		Name:        " Vendor ",
		BaseURL:     " https://vendor.example.com/ ",
		Username:    " user@example.com ",
		Password:    " password ",
		ManualRatio: 7.2,
	})
	if err != nil {
		t.Fatalf("NewUpstreamSite returned error: %v", err)
	}

	if site.Name != "Vendor" || site.BaseURL != "https://vendor.example.com" || site.Username != "user@example.com" {
		t.Fatalf("unexpected upstream site: %+v", site)
	}
	if site.Password != "password" || site.RechargeRatioCNYPerUSD != 7.2 || site.RechargeRatioSource != "manual" {
		t.Fatalf("unexpected upstream credentials/ratio: %+v", site)
	}
	if !site.SyncEnabled || site.SyncIntervalSeconds != 600 || site.Status != SiteStatusActive {
		t.Fatalf("unexpected sync defaults: %+v", site)
	}
}
