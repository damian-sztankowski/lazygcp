package gcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanLocalTerraformAndDriftCorrelation(t *testing.T) {
	tmpDir := t.TempDir()

	// Write a realistic terraform.tfstate with GCS bucket (PAP=enforced) and Firewall (IAP-only)
	tfstate := `{
  "version": 4,
  "resources": [
    {
      "mode": "managed",
      "type": "google_storage_bucket",
      "name": "kyc_passports",
      "instances": [
        {
          "attributes": {
            "name": "acme-customer-kyc-passports-prod",
            "public_access_prevention": "enforced"
          }
        }
      ]
    },
    {
      "mode": "managed",
      "type": "google_compute_firewall",
      "name": "allow_ssh",
      "instances": [
        {
          "attributes": {
            "name": "allow-ssh-world-0-0-0-0",
            "disabled": false,
            "source_ranges": ["35.235.240.0/20"]
          }
        }
      ]
    },
    {
      "mode": "managed",
      "type": "google_sql_database_instance",
      "name": "prod_orders_pg16",
      "instances": [
        {
          "attributes": {
            "name": "prod-orders-pg16"
          }
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(tmpDir, "terraform.tfstate"), []byte(tfstate), 0644); err != nil {
		t.Fatal(err)
	}

	// Write an HCL file declaring a Cloud Run service not yet in local state
	tfHCL := `
resource "google_cloud_run_v2_service" "invoice_renderer" {
  name     = "invoice-pdf-renderer"
  location = "us-central1"
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "services.tf"), []byte(tfHCL), 0644); err != nil {
		t.Fatal(err)
	}

	state := BuildMockStateWithOptions("acme-fintech-prod-01", "sre@acme.io", FetchOptions{
		TFDir:    tmpDir,
		GateOpts: DefaultWriteGateOptions(),
	})

	// 1. Verify GCS KYC bucket detected live-vs-tfstate DRIFT (TF=enforced vs LIVE=PUBLIC allUsers) + VPC-SC DRY-RUN + Toxic Combo!
	kycCorr := state.Correlations["gcs-kyc-documents"]
	if kycCorr == nil {
		t.Fatal("expected correlation entry for gcs-kyc-documents")
	}
	if kycCorr.Terraform.Status != "DRIFTED" {
		t.Errorf("expected gcs-kyc-documents Terraform status DRIFTED, got %s (%s)", kycCorr.Terraform.Status, kycCorr.Terraform.Summary)
	}
	if kycCorr.VPCSC.Status != "DRY-RUN" || kycCorr.VPCSC.APIService != "storage.googleapis.com" {
		t.Errorf("expected gcs-kyc-documents VPC-SC DRY-RUN on storage.googleapis.com, got %s (%s)", kycCorr.VPCSC.Status, kycCorr.VPCSC.APIService)
	}
	if len(kycCorr.ToxicCombos) == 0 {
		t.Error("expected multi-axis Toxic Combinations on publicly exposed KYC bucket in VPC-SC dry-run")
	}

	// 2. Verify Cloud SQL is MANAGED in local state AND ENFORCED inside VPC-SC!
	sqlCorr := state.Correlations["sql-prod-orders"]
	if sqlCorr == nil {
		t.Fatal("expected correlation entry for sql-prod-orders")
	}
	if sqlCorr.Terraform.Status != "MANAGED" {
		t.Errorf("expected sql-prod-orders Terraform status MANAGED, got %s", sqlCorr.Terraform.Status)
	}
	if sqlCorr.VPCSC.Status != "ENFORCED" || sqlCorr.VPCSC.APIService != "sqladmin.googleapis.com" {
		t.Errorf("expected sql-prod-orders VPC-SC ENFORCED on sqladmin.googleapis.com, got %s (%s)", sqlCorr.VPCSC.Status, sqlCorr.VPCSC.APIService)
	}

	// 3. Verify invoice-pdf-renderer matched services.tf as DECLARED (no local tfstate entry)
	invCorr := state.Correlations["run-invoice-pdf"]
	if invCorr == nil || invCorr.Terraform.Status != "DECLARED" {
		t.Errorf("expected run-invoice-pdf Terraform status DECLARED from services.tf, got %+v", invCorr)
	}

	// 4. Verify Firewall drift (TF=35.235.240.0/20 vs LIVE=0.0.0.0/0)
	fwCorr := state.Correlations["net-vpc-connector"]
	if fwCorr == nil || fwCorr.Terraform.Status != "DRIFTED" {
		t.Errorf("expected firewall Terraform status DRIFTED, got %+v", fwCorr)
	}

	// 5. Verify Shared Service Account lateral movement chain between checkout-payment-api and legacy-jumpbox-vm-01
	runCorr := state.Correlations["run-checkout-api"]
	if runCorr == nil {
		t.Fatal("expected correlation entry for run-checkout-api")
	}
	if len(runCorr.IAM.SharedWith) == 0 || !strings.Contains(strings.Join(runCorr.IAM.SharedWith, ","), "legacy-jumpbox-vm-01") {
		t.Errorf("expected checkout-payment-api to correlate shared Default Compute SA with legacy-jumpbox-vm-01, got %v", runCorr.IAM.SharedWith)
	}
	if runCorr.Cost.ChainMonthlyCost <= runCorr.Cost.MonthlyCost {
		t.Errorf("expected correlated SA chain cost ($%.0f) > single resource cost ($%.0f)", runCorr.Cost.ChainMonthlyCost, runCorr.Cost.MonthlyCost)
	}
	if !strings.Contains(runCorr.UnifiedTerraformHCL, "google_access_context_manager_service_perimeter") {
		t.Error("expected UnifiedTerraformHCL to include VPC-SC perimeter remediation block for unprotected run.googleapis.com")
	}
	if state.CorrelationSummary.SharedIdentityChains < 1 || state.CorrelationSummary.ToxicComboCount < 2 {
		t.Errorf("expected non-zero shared SA chains and toxic combos in summary, got %+v", state.CorrelationSummary)
	}
}
