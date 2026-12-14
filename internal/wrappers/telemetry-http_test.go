package wrappers

import "testing"

func TestLowercaseTelemetryFields(t *testing.T) {
	in := &DataForAITelemetry{Status: " Success ", Engine: "IaC", Agent: "Claude-cli"}
	got := lowercaseTelemetryFields(in)
	if got.Status != "success" || got.Engine != "iac" || got.Agent != "Claude-cli" {
		t.Fatalf("unexpected fields: %+v", got)
	}
	if in.Status != " Success " || in.Engine != "IaC" {
		t.Fatal("input must not be modified")
	}
	if lowercaseTelemetryFields(nil) != nil {
		t.Fatal("nil must stay nil")
	}
}
