package gcp

import (
	"strings"
	"testing"
	"time"
)

func TestDetectProdProject(t *testing.T) {
	cases := []struct {
		projectID string
		labels    map[string]string
		wantProd  bool
	}{
		{"acme-fintech-prod-01", nil, true},
		{"payments-prd-eu", nil, true},
		{"core-production", nil, true},
		{"pci-ledger-01", nil, true},
		{"acme-nonprod-01", nil, false},
		{"acme-non-prod-app", nil, false},
		{"acme-preprod-eu", nil, false},
		{"acme-staging-02", nil, false},
		{"acme-dev-sandbox", nil, false},
		{"acme-neutral-id", map[string]string{"env": "prod"}, true},
		{"acme-neutral-id", map[string]string{"prod-unwritable": "true"}, true},
		{"acme-neutral-id", map[string]string{"env": "staging"}, false},
	}

	for _, tc := range cases {
		got, _ := DetectProdProject(tc.projectID, tc.labels)
		if got != tc.wantProd {
			t.Errorf("DetectProdProject(%q, %v) = %v, want %v", tc.projectID, tc.labels, got, tc.wantProd)
		}
	}
}

func TestClassifyCommandAllServices(t *testing.T) {
	tests := []struct {
		cmd        string
		wantMutate bool
		wantClass  WriteOpClass
	}{
		// Read-only commands must be allowed
		{"gcloud run services describe api --region=europe-west1", false, OpReadOnly},
		{"gcloud projects get-iam-policy acme-prod --format=json", false, OpReadOnly},
		{"gcloud billing projects describe acme-prod --format=json", false, OpReadOnly},
		{"gcloud compute firewall-rules describe allow-ssh --project=acme-prod", false, OpReadOnly},
		{"gcloud logging read 'severity>=ERROR' --limit=10", false, OpReadOnly},

		// Mutating & privileged commands across ALL GCP services (NOT just Cloud SQL!)
		{"gcloud run services update-traffic api --to-revisions=rev1=100", true, OpMutateCloudRun},
		{"gcloud projects remove-iam-policy-binding acme-prod --member=user:a@b.io --role=roles/editor", true, OpMutateIAM},
		{"gcloud compute instances stop vm-01 --zone=europe-west1-b", true, OpMutateComputeGKE},
		{"gcloud compute ssh vm-01 --zone=europe-west1-b --tunnel-through-iap", true, OpInteractiveShell},
		{"cloud-sql-proxy acme-prod:europe-west1:db --port=5432", true, OpProxyTunnel},
		{"gcloud storage buckets update gs://kyc --public-access-prevention", true, OpMutateStorageSQL},
		{"gcloud secrets versions access latest --secret=stripe-key", true, OpMutateSecrets},
		{"gcloud compute firewall-rules update allow-ssh --disabled --project=acme-prod", true, OpMutateNetworkVPCSC},
		{"gcloud services enable iap.googleapis.com --project=acme-prod", true, OpMutateVertexAI},
		{"gcloud compute disks delete orphan-disk --zone=europe-west1-b --quiet", true, OpMutateFinOps},
		{"kubectl delete pod checkout-0", true, OpMutateComputeGKE},
	}

	for _, tc := range tests {
		gotClass, gotMut := ClassifyCommand(tc.cmd)
		if gotMut != tc.wantMutate || gotClass != tc.wantClass {
			t.Errorf("ClassifyCommand(%q) = (%s, %v), want (%s, %v)", tc.cmd, gotClass, gotMut, tc.wantClass, tc.wantMutate)
		}
	}
}

func TestUniversalProdWriteGateLifecycleAndTTL(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	gate := NewWriteGateState("acme-fintech-prod-01", "sre@acme.io", map[string]string{"env": "prod"}, WriteGateOptions{
		BreakGlassTTL: 3 * time.Minute,
	})
	gate.nowFn = func() time.Time { return now }

	locked, strictRO, isProd, _, _, _ := gate.StatusSnapshot()
	if !locked || strictRO || !isProd {
		t.Fatalf("expected auto-locked prod gate (locked=%v strictRO=%v isProd=%v)", locked, strictRO, isProd)
	}

	// Verify writes are blocked across EVERY GCP service domain (not only Cloud SQL!)
	blockedOps := []WriteAction{
		{Category: CatCloudRun, OpClass: OpMutateCloudRun, ResourceName: "checkout-api", Command: "gcloud run services update-traffic checkout-api --to-revisions=ok=100"},
		{Category: CatIAMZero, OpClass: OpMutateIAM, ResourceName: "default-sa", Command: "gcloud projects remove-iam-policy-binding acme-fintech-prod-01 --role=roles/editor"},
		{Category: CatGKECompute, OpClass: OpInteractiveShell, ResourceName: "vm-01", Command: "gcloud compute ssh vm-01 --tunnel-through-iap"},
		{Category: CatStorageSQL, OpClass: OpMutateStorageSQL, ResourceName: "gs://kyc", Command: "gcloud storage buckets update gs://kyc --public-access-prevention"},
		{Category: CatSecretsEnv, OpClass: OpMutateSecrets, ResourceName: "stripe-key", Command: "gcloud secrets versions access latest --secret=stripe-key"},
		{Category: CatNetworkVPC, OpClass: OpMutateNetworkVPCSC, ResourceName: "fw-ssh", Command: "gcloud compute firewall-rules update fw-ssh --disabled"},
		{Category: CatFinOps, OpClass: OpMutateFinOps, ResourceName: "disk-1", Command: "gcloud compute disks delete disk-1 --quiet"},
		{Category: CatTimeMachine, OpClass: OpMutateAuditRevert, ResourceName: "evt-1", Command: "gcloud compute instances stop vm-01"},
	}
	for _, act := range blockedOps {
		dec := gate.Evaluate(act)
		if dec.Allowed {
			t.Errorf("expected prod gate to BLOCK %s (%s)", act.OpClass, act.ResourceName)
		}
		if !dec.CanUnlock {
			t.Errorf("expected break-glass unlock to be available when not --read-only")
		}
	}

	// Read-only operations MUST remain allowed even while locked
	readDec := gate.Evaluate(WriteAction{
		Category:     CatCloudRun,
		OpClass:      OpReadOnly,
		ResourceName: "checkout-api",
		Command:      "gcloud run services describe checkout-api --format=yaml",
	})
	if !readDec.Allowed {
		t.Fatalf("expected pure read-only describe command to be allowed, got: %s", readDec.Reason)
	}

	// Defense-in-depth: even if caller claims OpReadOnly, a mutating command string MUST be intercepted
	sneakyDec := gate.Evaluate(WriteAction{
		Category:     CatNetworkVPC,
		OpClass:      OpReadOnly,
		ResourceName: "fw-ssh",
		Command:      "gcloud compute firewall-rules update fw-ssh --disabled",
	})
	if sneakyDec.Allowed {
		t.Fatal("expected defense-in-depth ClassifyCommand to block mutating command disguised as OpReadOnly")
	}

	// Wrong project ID must fail break-glass unlock
	if err := gate.UnlockBreakGlass("wrong-project", "INC-123"); err == nil {
		t.Fatal("expected UnlockBreakGlass to reject wrong project ID")
	}

	// Exact project ID unlocks for TTL
	if err := gate.UnlockBreakGlass("acme-fintech-prod-01", "INC-4021 emergency rollback"); err != nil {
		t.Fatalf("expected UnlockBreakGlass to succeed: %v", err)
	}
	dec := gate.Evaluate(blockedOps[0])
	if !dec.Allowed {
		t.Fatalf("expected write to be allowed during break-glass window, got: %s", dec.Reason)
	}

	// Advance clock past TTL -> must automatically re-lock!
	now = now.Add(4 * time.Minute)
	decAfterTTL := gate.Evaluate(blockedOps[0])
	if decAfterTTL.Allowed {
		t.Fatal("expected Universal Prod Unwritable Gate to auto-relock after break-glass TTL expiry")
	}

	// Switching to a non-prod project unlocks; switching back to prod auto-locks immediately!
	gate.ReevaluateForProject("acme-staging-02", map[string]string{"env": "staging"})
	locked, _, _, _, _, _ = gate.StatusSnapshot()
	if locked {
		t.Fatal("expected non-prod project to be writable by default")
	}
	gate.ReevaluateForProject("acme-fintech-prod-01", nil)
	locked, _, _, _, _, _ = gate.StatusSnapshot()
	if !locked {
		t.Fatal("expected switching back to prod project to immediately re-lock Universal Prod Unwritable Gate")
	}
}

func TestStrictReadOnlyCannotBeUnlocked(t *testing.T) {
	gate := NewWriteGateState("acme-dev-sandbox", "dev@acme.io", nil, WriteGateOptions{
		StrictReadOnly: true,
	})
	locked, strictRO, _, _, _, _ := gate.StatusSnapshot()
	if !locked || !strictRO {
		t.Fatalf("expected --read-only to lock even non-prod projects")
	}
	if err := gate.UnlockBreakGlass("acme-dev-sandbox", "override"); err == nil || !strings.Contains(err.Error(), "--read-only") {
		t.Fatalf("expected UnlockBreakGlass to fail in --read-only mode, got: %v", err)
	}
	_, err := ExecuteGuardedShellCommand(gate, WriteAction{
		OpClass:      OpMutateFinOps,
		ResourceName: "disk-1",
		Command:      "gcloud compute disks delete disk-1",
	})
	if err == nil || !strings.Contains(err.Error(), "BLOCKED") {
		t.Fatalf("expected ExecuteGuardedShellCommand to block write in --read-only mode, got: %v", err)
	}
}
