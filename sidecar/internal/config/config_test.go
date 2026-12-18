package config

import (
	"testing"
	"time"
)

func TestParseDisabledFeatures(t *testing.T) {
	features, err := ParseDisabledFeatures("")
	if err != nil || features == nil || !features.StaleCheck || !features.Verifier || !features.Fencing || !features.RiskGate {
		t.Fatalf("defaults = %+v err=%v", features, err)
	}
	features, err = ParseDisabledFeatures("verifier, stale")
	if err != nil {
		t.Fatal(err)
	}
	if features.Verifier || features.StaleCheck || !features.Fencing || !features.RiskGate {
		t.Fatalf("parsed features = %+v", features)
	}
	if _, err := ParseDisabledFeatures("unknown"); err == nil {
		t.Fatal("expected unknown feature error")
	}
}

func TestDefaultConfigIncludesReliabilitySettings(t *testing.T) {
	cfg := Default()
	if cfg.ClarifyGate != ClarifyEnforce || cfg.ClarifyTimeout <= 0 || cfg.GroundingTimeout <= 0 {
		t.Fatalf("unexpected stability defaults: %+v", cfg)
	}
	if cfg.GroundingAPIKeyEnv != "ICODE_DIVE_GROUNDING_API_KEY" || cfg.ClarifyAPIKeyEnv != "ICODE_DIVE_CLARIFY_API_KEY" {
		t.Fatalf("unexpected key env names: %+v", cfg)
	}
	if cfg.GroundingMode != GroundingPrefer || cfg.GroundingTimeout != 10*time.Second || cfg.GroundingMaxWidth != 1280 {
		t.Fatalf("unexpected grounding defaults: %+v", cfg)
	}
	if mode, err := ParseGroundingMode("require"); err != nil || mode != GroundingRequire {
		t.Fatalf("ParseGroundingMode require = %q err=%v", mode, err)
	}
	if _, err := ParseGroundingMode("bogus"); err == nil {
		t.Fatal("expected invalid grounding mode error")
	}
}
