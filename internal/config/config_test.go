package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("TIANFA_HTTP_ADDR", "")
	t.Setenv("TIANFA_PROXY_ADDR", "")
	t.Setenv("TIANFA_DATABASE_URL", "")
	t.Setenv("TIANFA_DATA_DIR", "")
	t.Setenv("TIANFA_LOG_LEVEL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.ProxyAddr != "127.0.0.1:8081" {
		t.Fatalf("ProxyAddr = %q", cfg.ProxyAddr)
	}
	if cfg.DataDir != "./data" {
		t.Fatalf("DataDir = %q", cfg.DataDir)
	}
}

func TestLoadRejectsInvalidLogLevel(t *testing.T) {
	t.Setenv("TIANFA_LOG_LEVEL", "verbose")
	if _, err := Load(); err == nil {
		t.Fatal("Load() expected an error")
	}
}

func TestLoadCostRates(t *testing.T) {
	t.Setenv("TIANFA_COST_INPUT_MINOR_PER_MILLION", "12.5")
	t.Setenv("TIANFA_COST_OUTPUT_MINOR_PER_MILLION", "30")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InputCostPerMillion != 12.5 || cfg.OutputCostPerMillion != 30 {
		t.Fatalf("cost = %v/%v", cfg.InputCostPerMillion, cfg.OutputCostPerMillion)
	}
}

func TestLoadRejectsNegativeCost(t *testing.T) {
	t.Setenv("TIANFA_COST_INPUT_MINOR_PER_MILLION", "-1")
	if _, err := Load(); err == nil {
		t.Fatal("Load() expected an error")
	}
}

func TestLoadLabSwitch(t *testing.T) {
	t.Setenv("TIANFA_LAB_ALLOW_PRIVATE", "1")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.AllowPrivateTargets {
		t.Fatal("lab switch was not enabled")
	}
}

func TestLoadOAST(t *testing.T) {
	t.Setenv("TIANFA_OAST_PROVIDER", "webhook")
	t.Setenv("TIANFA_OAST_WEBHOOK_BASE", "https://webhook.site")
	t.Setenv("TIANFA_OAST_TTL_SECONDS", "1200")
	t.Setenv("TIANFA_OAST_MAX_PER_RUN", "3")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OASTProvider != "webhook" || cfg.OASTWebhookBase != "https://webhook.site" || cfg.OASTTTL.Seconds() != 1200 || cfg.OASTMaxPerRun != 3 {
		t.Fatalf("oast=%+v", cfg)
	}
}

func TestLoadRejectsInvalidOAST(t *testing.T) {
	t.Setenv("TIANFA_OAST_PROVIDER", "interactsh")
	if _, err := Load(); err == nil {
		t.Fatal("unknown OAST provider must fail")
	}
	t.Setenv("TIANFA_OAST_PROVIDER", "webhook")
	t.Setenv("TIANFA_OAST_TTL_SECONDS", "10")
	if _, err := Load(); err == nil {
		t.Fatal("too-short OAST TTL must fail")
	}
}

func TestAssetEnrichDefaultAndOverride(t *testing.T) {
	cfg, err := Load()
	if err != nil || !cfg.AssetEnrich {
		t.Fatalf("default enrich=%v err=%v", cfg.AssetEnrich, err)
	}
	t.Setenv("TIANFA_ASSET_ENRICH", "false")
	cfg, err = Load()
	if err != nil || cfg.AssetEnrich {
		t.Fatalf("override enrich=%v err=%v", cfg.AssetEnrich, err)
	}
}

func TestWorkerRefuelDefaultAndOverride(t *testing.T) {
	cfg, err := Load()
	if err != nil || !cfg.WorkerRefuel {
		t.Fatalf("default refuel=%v err=%v", cfg.WorkerRefuel, err)
	}
	t.Setenv("TIANFA_WORKER_REFUEL", "false")
	cfg, err = Load()
	if err != nil || cfg.WorkerRefuel {
		t.Fatalf("override refuel=%v err=%v", cfg.WorkerRefuel, err)
	}
}
