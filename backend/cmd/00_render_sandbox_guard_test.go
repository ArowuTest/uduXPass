package main

import "testing"

func TestRenderSandboxDeploymentCorrectsStaleProductionLabel(t *testing.T) {
	values := map[string]string{
		"ENV":                 "production",
		"RENDER":              "true",
		"PAYSTACK_MODE":       "test",
		"PAYSTACK_SECRET_KEY": "sk_test_example",
	}
	if !isRenderSandboxDeployment(getter(values)) {
		t.Fatal("expected Render test deployment to be recognized as sandbox")
	}
}

func TestRenderSandboxDeploymentDoesNotWeakenLiveProduction(t *testing.T) {
	values := map[string]string{
		"ENV":                         "production",
		"RENDER":                      "true",
		"PAYSTACK_MODE":               "live",
		"PAYSTACK_SECRET_KEY":         "sk_live_example",
		"PAYSTACK_PUBLIC_KEY":         "pk_live_example",
		"UDUXPASS_RENDER_PRODUCTION": "YES",
	}
	if isRenderSandboxDeployment(getter(values)) {
		t.Fatal("explicit Render production must remain subject to the production guard")
	}
}

func TestRenderSandboxDeploymentRequiresRenderRuntime(t *testing.T) {
	values := map[string]string{
		"ENV":                 "production",
		"PAYSTACK_MODE":       "test",
		"PAYSTACK_SECRET_KEY": "sk_test_example",
	}
	if isRenderSandboxDeployment(getter(values)) {
		t.Fatal("non-Render production must not be downgraded")
	}
}
