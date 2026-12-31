package main

import (
	"strings"
	"testing"

	"github.com/damian-sztankowski/lazygcp/internal/gcp"
	"github.com/damian-sztankowski/lazygcp/internal/tui"
)

func TestBuildMockStateAndTUI(t *testing.T) {
	proj := gcp.BuildMockState("acme-fintech-prod-01", "sre@acme.io")
	if proj == nil {
		t.Fatal("expected non-nil project state")
	}
	if proj.ProjectID != "acme-fintech-prod-01" {
		t.Errorf("expected project ID acme-fintech-prod-01, got %s", proj.ProjectID)
	}
	if len(proj.Resources) == 0 {
		t.Error("expected demo project to contain resources across modules 1-9")
	}
	if !proj.BillingEnabled || proj.BillingAccountID == "" {
		t.Error("expected demo project to include active Cloud Billing telemetry")
	}

	var sawPoweredOnVM, sawPoweredOffVM, sawBillingCard, sawIAMResource bool
	for _, r := range proj.Resources {
		if r.Category == gcp.CatGKECompute && strings.Contains(r.Kind, "Compute") {
			if strings.Contains(r.Status, "POWERED ON") {
				sawPoweredOnVM = true
			}
			if strings.Contains(r.Status, "POWERED OFF") {
				sawPoweredOffVM = true
			}
		}
		if r.Category == gcp.CatFinOps && strings.Contains(r.Kind, "Cloud Billing") {
			sawBillingCard = true
		}
		if r.Category == gcp.CatIAMZero && r.IAMInfo != nil {
			sawIAMResource = true
		}
	}
	if !sawPoweredOnVM || !sawPoweredOffVM {
		t.Errorf("expected both POWERED ON and POWERED OFF VMs in demo state (got on=%v, off=%v)", sawPoweredOnVM, sawPoweredOffVM)
	}
	if !sawBillingCard {
		t.Error("expected Cloud Billing overview row in Module 8 (CatFinOps)")
	}
	if !sawIAMResource {
		t.Error("expected live IAM policy & security assessment resources in Module 2 (CatIAMZero)")
	}

	app := tui.NewApp(proj)
	frame := app.RenderFrame()
	if !strings.Contains(frame, "acme-fintech-prod-01") {
		t.Error("expected rendered TUI frame to display project ID")
	}
	if !strings.Contains(frame, "[a] Cloud Logs") {
		t.Error("expected inspector tab bar to display '[a] Cloud Logs'")
	}
	if strings.Contains(frame, "Logs & AI") {
		t.Error("did not expect 'Logs & AI' in inspector tab bar")
	}

	// Verify SSH Connection Mode Selector Modal & IAP Best-Practices Prompt on Module 3 (Compute VM)
	app.ActiveCat = gcp.CatGKECompute
	app.ShowSSHModal = true
	sshFrame := app.RenderFrame()
	if !strings.Contains(sshFrame, "Direct SSH") || !strings.Contains(sshFrame, "IAP Tunnel SSH") {
		t.Error("expected SSH Mode Selector Modal to offer both Direct SSH and IAP Tunnel SSH")
	}
	app.SSHModalPromptIAP = true
	iapPromptFrame := app.RenderFrame()
	if !strings.Contains(iapPromptFrame, "35.235.240.0/20") || !strings.Contains(iapPromptFrame, "iap.tunnelResourceAccessor") {
		t.Error("expected IAP Best-Practices Configuration prompt to show 35.235.240.0/20 firewall rule and roles/iap.tunnelResourceAccessor")
	}
}

func TestCrossCorrelationMatrixAndUniversalProdUnwritableGate(t *testing.T) {
	proj := gcp.BuildMockState("acme-fintech-prod-01", "sre@acme.io")
	app := tui.NewApp(proj)
	app.Width = 140
	app.Height = 38

	// 1. Verify Universal Prod Unwritable Gate is auto-engaged on prod project in top bar
	initialFrame := app.RenderFrame()
	if !strings.Contains(initialFrame, "PROD UNWRITABLE") {
		t.Error("expected Top Telemetry Bar to display 'PROD UNWRITABLE' badge on production project")
	}

	// 2. Verify Module [0 :corr] Cross-Correlation Matrix (Terraform ↔ VPC-SC ↔ IAM ↔ Cost)
	app.HandleKey("0")
	if app.ActiveCat != gcp.CatCrossCorrelation || app.InspectorTab != tui.TabCorrelation {
		t.Fatalf("expected key '0' to open CatCrossCorrelation with TabCorrelation, got cat=%v tab=%v", app.ActiveCat, app.InspectorTab)
	}
	corrFrame := app.RenderFrame()
	for _, want := range []string{"4-AXIS MATRIX", "TERRAFORM", "VPC-SC", "IAM BLAST", "TOXIC COMBINATIONS"} {
		if !strings.Contains(corrFrame, want) {
			t.Errorf("expected Cross-Correlation Matrix frame to contain %q", want)
		}
	}

	// 3. Verify Universal Prod Unwritable Gate blocks mutations across MULTIPLE services beyond Cloud SQL
	// (a) Cloud Run rollback [r]
	app.HandleKey("1")
	app.HandleKey("r")
	if !app.ShowGateBlockedModal {
		t.Fatal("expected Universal Prod Unwritable Gate to block Cloud Run rollback [r]")
	}
	blockedFrame := app.RenderFrame()
	if !strings.Contains(blockedFrame, "WRITE OPERATION BLOCKED") || !strings.Contains(blockedFrame, "CLOUD_RUN_MUTATION") {
		t.Error("expected Gate Blocked Modal to report CLOUD_RUN_MUTATION")
	}
	app.HandleKey("esc")

	// (b) IAM remediation [f]
	app.HandleKey("2")
	app.HandleKey("f")
	if !app.ShowGateBlockedModal || app.BlockedDecision.OpClass != gcp.OpMutateIAM {
		t.Fatalf("expected Universal Prod Unwritable Gate to block IAM mutation [f], got modal=%v class=%s", app.ShowGateBlockedModal, app.BlockedDecision.OpClass)
	}
	app.HandleKey("esc")

	// (c) Compute Engine VM interactive SSH [s]
	app.HandleKey("3")
	app.HandleKey("j") // select legacy-jumpbox-vm-01 (POWERED ON)
	app.HandleKey("s")
	if !app.ShowGateBlockedModal || app.BlockedDecision.OpClass != gcp.OpInteractiveShell {
		t.Fatalf("expected Universal Prod Unwritable Gate to block VM SSH [s], got modal=%v class=%s", app.ShowGateBlockedModal, app.BlockedDecision.OpClass)
	}
	app.HandleKey("esc")

	// (d) Secret Manager payload unmask [x]
	app.HandleKey("5")
	app.HandleKey("x")
	if !app.ShowGateBlockedModal || app.BlockedDecision.OpClass != gcp.OpMutateSecrets {
		t.Fatalf("expected Universal Prod Unwritable Gate to block Secret Manager unmask [x], got modal=%v class=%s", app.ShowGateBlockedModal, app.BlockedDecision.OpClass)
	}
	app.HandleKey("esc")

	// (e) VPC Firewall emergency block [b]
	app.HandleKey("6")
	app.HandleKey("b")
	if !app.ShowGateBlockedModal || app.BlockedDecision.OpClass != gcp.OpMutateNetworkVPCSC {
		t.Fatalf("expected Universal Prod Unwritable Gate to block VPC Firewall [b], got modal=%v class=%s", app.ShowGateBlockedModal, app.BlockedDecision.OpClass)
	}
	app.HandleKey("esc")

	// (f) Gate Policy & Audit Modal [G] displays blocked attempts & universal coverage
	app.HandleKey("G")
	if !app.ShowGatePolicyModal {
		t.Fatal("expected [G] to open Gate Policy & Audit Modal")
	}
	policyFrame := app.RenderFrame()
	if !strings.Contains(policyFrame, "Protected Service Domains") || !strings.Contains(policyFrame, "BLOCKED") {
		t.Error("expected Gate Policy Modal to render protected service domains and BLOCKED audit trail")
	}
	app.HandleKey("esc")

	// 4. Verify Break-Glass Unlock [U] flow (type exact Project ID + Enter) & Manual Re-Lock [L]
	app.HandleKey("U")
	if !app.ShowBreakGlassModal {
		t.Fatal("expected [U] to open Break-Glass Unlock Modal")
	}
	bgFrame := app.RenderFrame()
	if !strings.Contains(bgFrame, "BREAK-GLASS EMERGENCY UNLOCK") {
		t.Error("expected Break-Glass Modal title")
	}
	for _, ch := range "acme-fintech-prod-01" {
		app.HandleKey(string(ch))
	}
	app.HandleKey("enter")
	if app.ShowBreakGlassModal {
		t.Fatalf("expected valid project ID to close Break-Glass Modal and unlock gate (err=%q)", app.BreakGlassError)
	}
	locked, _, _, _, rem, _ := app.State.WriteGate.StatusSnapshot()
	if locked || rem <= 0 {
		t.Fatalf("expected Break-Glass unlock to open timed write window, got locked=%v rem=%v", locked, rem)
	}
	// Re-lock via [L]
	app.HandleKey("L")
	locked, _, _, _, _, _ = app.State.WriteGate.StatusSnapshot()
	if !locked {
		t.Fatal("expected [L] to immediately re-lock Universal Prod Unwritable Gate")
	}
}
