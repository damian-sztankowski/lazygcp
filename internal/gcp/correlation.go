package gcp

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// VPCSCPerimeter represents a live or simulated Google Cloud VPC Service Controls Service Perimeter.
type VPCSCPerimeter struct {
	Name                  string
	Title                 string
	PolicyName            string
	Type                  string // PERIMETER_TYPE_REGULAR or PERIMETER_TYPE_BRIDGE
	Mode                  string // ENFORCED, DRY-RUN, MIXED
	EnforcedProjects      []string
	DryRunProjects        []string
	EnforcedServices      []string
	DryRunServices        []string
	VPCAccessibleServices []string
	IngressRulesCount     int
	EgressRulesCount      int
	Description           string
}

// TerraformCorrelation captures IaC ownership and live-vs-Terraform drift status for a GCP resource.
type TerraformCorrelation struct {
	Status      string   // MANAGED, DRIFTED, DECLARED, UNMANAGED
	Address     string   // e.g. google_cloud_run_v2_service.checkout_payment_api
	SourceFile  string   // e.g. infra/cloud_run.tf or terraform.tfstate
	DriftFields []string // concrete drifted attributes detected
	ImportCmd   string
	Summary     string
}

// VPCSCCorrelation captures VPC Service Controls data-exfiltration protection posture for a resource's API.
type VPCSCCorrelation struct {
	APIService       string // e.g. storage.googleapis.com
	Status           string // ENFORCED, DRY-RUN, UNPROTECTED, N/A
	PerimeterName    string
	IngressRules     int
	EgressRules      int
	ExfiltrationRisk RiskLevel
	Summary          string
}

// IAMCorrelation captures the live identity, roles, blast radius, and cross-service peer overlap for a resource.
type IAMCorrelation struct {
	Principal         string
	EffectiveRoles    []string
	GrantedPermsCount int
	UsedPermsCount    int
	ExcessPct         float64
	RiskFlags         []string
	SharedWith        []string // other resources sharing the exact same principal
	Risk              RiskLevel
	Summary           string
}

// CostCorrelation captures FinOps burn-rate attribution and correlated cross-service chain spend.
type CostCorrelation struct {
	MonthlyCost      float64
	WasteAmount      float64
	ShareOfBillPct   float64
	ChainMonthlyCost float64
	ChainWasteAmount float64
	Summary          string
}

// ToxicCombination represents a multi-axis risk that cannot be seen in any single-service module alone.
type ToxicCombination struct {
	ID          string
	Severity    RiskLevel
	Title       string
	Axes        []string // subset of: Terraform, VPC-SC, IAM, Cost, Network
	Description string
	Remediation string
}

// ResourceCorrelation links a single GCP resource across Terraform ↔ VPC-SC ↔ IAM ↔ Cost.
type ResourceCorrelation struct {
	ResourceID          string
	ResourceName        string
	Category            ResourceCategory
	Kind                string
	Region              string
	Terraform           TerraformCorrelation
	VPCSC               VPCSCCorrelation
	IAM                 IAMCorrelation
	Cost                CostCorrelation
	ToxicCombos         []ToxicCombination
	PeerResources       []string
	CompositeScore      int // 0..100 (higher = more severe multi-axis risk)
	Risk                RiskLevel
	CorrelationGraph    []string
	UnifiedTerraformHCL string
}

// CorrelationSummary aggregates project-wide cross-correlation metrics across all 4 axes.
type CorrelationSummary struct {
	TotalResources        int
	ManagedTF             int
	DriftedTF             int
	DeclaredTF            int
	UnmanagedTF           int
	VPCSCEnforced         int
	VPCSCDryRun           int
	VPCSCUnprotected      int
	IAMToxicIdentities    int
	SharedIdentityChains  int
	ToxicComboCount       int
	CorrelatedMonthlyCost float64
	CorrelatedWaste       float64
	LocalTFSource         string
}

// LocalTerraformIndex holds resources discovered from local terraform.tfstate and *.tf files.
type LocalTerraformIndex struct {
	RootDir       string
	StateFound    bool
	HCLFilesFound int
	ByTypeAndName map[string]localTFEntry // key: "<tfType>|<resourceName>"
	ByNameOnly    map[string]localTFEntry // fallback key: lower(resourceName)
}

type localTFEntry struct {
	InState    bool
	Address    string
	Type       string
	Label      string
	Name       string
	SourceFile string
	Attributes map[string]any
}

var (
	tfResourceHeaderRe = regexp.MustCompile(`resource\s+"(google_[a-zA-Z0-9_]+)"\s+"([a-zA-Z0-9_-]+)"\s*\{`)
	tfNameAttrRe       = regexp.MustCompile(`(?m)^\s*(?:name|secret_id|title|account_id|role_id)\s*=\s*"([^"]+)"`)
)

// ScanLocalTerraform scans a directory for terraform.tfstate and *.tf files using zero external dependencies.
func ScanLocalTerraform(tfDir string) *LocalTerraformIndex {
	idx := &LocalTerraformIndex{
		RootDir:       tfDir,
		ByTypeAndName: make(map[string]localTFEntry),
		ByNameOnly:    make(map[string]localTFEntry),
	}
	if strings.TrimSpace(tfDir) == "" {
		return idx
	}
	info, err := os.Stat(tfDir)
	if err != nil || !info.IsDir() {
		return idx
	}

	// 1. Parse terraform.tfstate if present in rootDir (or common subdirs up to depth 2).
	stateCandidates := []string{
		filepath.Join(tfDir, "terraform.tfstate"),
		filepath.Join(tfDir, "infra", "terraform.tfstate"),
		filepath.Join(tfDir, "terraform", "terraform.tfstate"),
	}
	for _, stPath := range stateCandidates {
		if raw, err := os.ReadFile(stPath); err == nil {
			idx.parseTFState(stPath, raw)
		}
	}

	// 2. Scan *.tf files up to depth 3 (skipping .git, .terraform, vendor, node_modules).
	baseDepth := strings.Count(filepath.Clean(tfDir), string(os.PathSeparator))
	_ = filepath.WalkDir(tfDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".terraform" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			curDepth := strings.Count(filepath.Clean(path), string(os.PathSeparator))
			if curDepth-baseDepth > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".tf") {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		idx.HCLFilesFound++
		relPath, rerr := filepath.Rel(tfDir, path)
		if rerr != nil {
			relPath = d.Name()
		}
		idx.parseHCLFile(filepath.ToSlash(relPath), string(raw))
		return nil
	})

	return idx
}

func (idx *LocalTerraformIndex) parseTFState(stPath string, raw []byte) {
	var stateDoc struct {
		Resources []struct {
			Module    string `json:"module"`
			Mode      string `json:"mode"`
			Type      string `json:"type"`
			Name      string `json:"name"`
			Instances []struct {
				Attributes map[string]any `json:"attributes"`
			} `json:"instances"`
		} `json:"resources"`
	}
	if json.Unmarshal(raw, &stateDoc) != nil {
		return
	}
	idx.StateFound = true
	relFile := filepath.Base(stPath)
	for _, r := range stateDoc.Resources {
		if r.Mode != "" && r.Mode != "managed" {
			continue
		}
		if !strings.HasPrefix(r.Type, "google_") {
			continue
		}
		addr := fmt.Sprintf("%s.%s", r.Type, r.Name)
		if r.Module != "" {
			addr = r.Module + "." + addr
		}
		for _, inst := range r.Instances {
			attrs := inst.Attributes
			resName := firstNonEmpty(
				asString(attrs["name"]),
				asString(attrs["secret_id"]),
				asString(attrs["title"]),
				asString(attrs["account_id"]),
				asString(attrs["email"]),
				asString(attrs["member"]),
				r.Name,
			)
			entry := localTFEntry{
				InState:    true,
				Address:    addr,
				Type:       r.Type,
				Label:      r.Name,
				Name:       resName,
				SourceFile: relFile,
				Attributes: attrs,
			}
			normName := normalizeResourceName(resName)
			idx.ByTypeAndName[r.Type+"|"+normName] = entry
			if normName != "" {
				idx.ByNameOnly[normName] = entry
			}
		}
	}
}

func (idx *LocalTerraformIndex) parseHCLFile(relPath, content string) {
	matches := tfResourceHeaderRe.FindAllStringSubmatchIndex(content, -1)
	for i, loc := range matches {
		tfType := content[loc[2]:loc[3]]
		tfLabel := content[loc[4]:loc[5]]
		blockStart := loc[1]
		blockEnd := len(content)
		if i+1 < len(matches) {
			blockEnd = matches[i+1][0]
		}
		if blockEnd-blockStart > 4000 {
			blockEnd = blockStart + 4000
		}
		snippet := content[blockStart:blockEnd]
		resName := tfLabel
		if nm := tfNameAttrRe.FindStringSubmatch(snippet); len(nm) > 1 {
			resName = nm[1]
		}
		normName := normalizeResourceName(resName)
		key := tfType + "|" + normName
		// Prefer state entry when both state and HCL exist, enriching SourceFile.
		if existing, ok := idx.ByTypeAndName[key]; ok {
			existing.SourceFile = relPath + " + " + existing.SourceFile
			idx.ByTypeAndName[key] = existing
			idx.ByNameOnly[normName] = existing
			continue
		}
		entry := localTFEntry{
			InState:    false,
			Address:    tfType + "." + tfLabel,
			Type:       tfType,
			Label:      tfLabel,
			Name:       resName,
			SourceFile: relPath,
		}
		idx.ByTypeAndName[key] = entry
		if _, exists := idx.ByNameOnly[normName]; !exists && normName != "" {
			idx.ByNameOnly[normName] = entry
		}
	}
}

func normalizeResourceName(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimPrefix(s, "gs://")
	if idx := strings.Index(s, " ("); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return lastSegment(s)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ResourceAPIService maps a GCPResource to its underlying Google Cloud API service name for VPC-SC evaluation.
func ResourceAPIService(r *GCPResource) string {
	if r == nil {
		return ""
	}
	kindLower := strings.ToLower(r.Kind)
	idLower := strings.ToLower(r.ID)
	switch r.Category {
	case CatCloudRun:
		if strings.HasPrefix(idLower, "fn-") || strings.Contains(kindLower, "function") {
			return "cloudfunctions.googleapis.com"
		}
		return "run.googleapis.com"
	case CatIAMZero:
		return "iam.googleapis.com"
	case CatGKECompute:
		if strings.HasPrefix(idLower, "gke-") || strings.Contains(kindLower, "gke") {
			return "container.googleapis.com"
		}
		return "compute.googleapis.com"
	case CatStorageSQL:
		if strings.HasPrefix(idLower, "gcs-") || strings.Contains(kindLower, "bucket") || strings.Contains(kindLower, "storage") {
			return "storage.googleapis.com"
		}
		return "sqladmin.googleapis.com"
	case CatSecretsEnv:
		return "secretmanager.googleapis.com"
	case CatNetworkVPC:
		if strings.HasPrefix(idLower, "vpcsc-") || strings.Contains(kindLower, "vpc-sc") {
			return "accesscontextmanager.googleapis.com"
		}
		return "compute.googleapis.com"
	case CatVertexAI:
		return "aiplatform.googleapis.com"
	case CatFinOps:
		if strings.HasPrefix(idLower, "finops-billing-") {
			return "cloudbilling.googleapis.com"
		}
		return "compute.googleapis.com"
	default:
		return ""
	}
}

func expectedTerraformTypes(r *GCPResource) []string {
	if r == nil {
		return nil
	}
	kindLower := strings.ToLower(r.Kind)
	idLower := strings.ToLower(r.ID)
	switch r.Category {
	case CatCloudRun:
		if strings.HasPrefix(idLower, "fn-") || strings.Contains(kindLower, "function") {
			return []string{"google_cloudfunctions2_function", "google_cloudfunctions_function"}
		}
		return []string{"google_cloud_run_v2_service", "google_cloud_run_service"}
	case CatIAMZero:
		return []string{"google_project_iam_member", "google_project_iam_binding", "google_service_account"}
	case CatGKECompute:
		if strings.HasPrefix(idLower, "gke-") || strings.Contains(kindLower, "gke") {
			return []string{"google_container_cluster"}
		}
		return []string{"google_compute_instance"}
	case CatStorageSQL:
		if strings.HasPrefix(idLower, "gcs-") || strings.Contains(kindLower, "bucket") {
			return []string{"google_storage_bucket"}
		}
		return []string{"google_sql_database_instance"}
	case CatSecretsEnv:
		return []string{"google_secret_manager_secret"}
	case CatNetworkVPC:
		if strings.HasPrefix(idLower, "vpcsc-") || strings.Contains(kindLower, "vpc-sc") {
			return []string{"google_access_context_manager_service_perimeter"}
		}
		return []string{"google_compute_firewall"}
	case CatVertexAI:
		return []string{"google_project_service", "google_vertex_ai_endpoint", "google_model_armor_template"}
	case CatFinOps:
		if strings.HasPrefix(idLower, "finops-billing-") {
			return []string{"google_billing_budget", "google_project"}
		}
		return []string{"google_compute_disk"}
	default:
		return nil
	}
}

// fetchProjectMetaAndVPCSCFast queries Cloud Resource Manager (project number, labels, org ancestry)
// and Access Context Manager v1 for live VPC Service Controls perimeters.
func fetchProjectMetaAndVPCSCFast(projectID, token string) (projectNumber string, labels map[string]string, orgID string, perimeters []VPCSCPerimeter, resources []GCPResource) {
	labels = make(map[string]string)

	// 1. Fetch project metadata (projectNumber + labels)
	projURL := fmt.Sprintf("https://cloudresourcemanager.googleapis.com/v1/projects/%s", url.PathEscape(projectID))
	if body, err := gcpRESTGet(projURL, token); err == nil {
		var p map[string]any
		if json.Unmarshal(body, &p) == nil {
			projectNumber = asString(p["projectNumber"])
			for k, v := range asMap(p["labels"]) {
				labels[k] = asString(v)
			}
		}
	}

	// 2. Discover parent organization ID via :getAncestry
	ancURL := fmt.Sprintf("https://cloudresourcemanager.googleapis.com/v1/projects/%s:getAncestry", url.PathEscape(projectID))
	if body, err := gcpRESTPost(ancURL, token, map[string]any{}); err == nil {
		var anc map[string]any
		if json.Unmarshal(body, &anc) == nil {
			for _, item := range asSlice(anc["ancestor"]) {
				rid := asMap(asMap(item)["resourceId"])
				if asString(rid["type"]) == "organization" {
					orgID = asString(rid["id"])
					break
				}
			}
		}
	}

	if orgID == "" {
		return projectNumber, labels, orgID, perimeters, resources
	}

	// 3. List Access Context Manager policies for the organization
	var policyNames []string
	polURL := fmt.Sprintf("https://accesscontextmanager.googleapis.com/v1/accessPolicies?parent=organizations/%s", url.PathEscape(orgID))
	if body, err := gcpRESTGet(polURL, token); err == nil {
		var wrapper map[string]any
		if json.Unmarshal(body, &wrapper) == nil {
			for _, pItem := range asSlice(wrapper["accessPolicies"]) {
				if pn := asString(asMap(pItem)["name"]); pn != "" {
					policyNames = append(policyNames, pn)
				}
			}
		}
	} else if out, err := runGcloudJSON("access-context-manager", "policies", "list", "--organization="+orgID, "--format=json"); err == nil {
		var list []map[string]any
		if json.Unmarshal(out, &list) == nil {
			for _, item := range list {
				if pn := asString(item["name"]); pn != "" {
					policyNames = append(policyNames, pn)
				}
			}
		}
	}

	// 4. List VPC-SC Service Perimeters for each Access Policy
	for _, polName := range policyNames {
		perimURL := fmt.Sprintf("https://accesscontextmanager.googleapis.com/v1/%s/servicePerimeters", polName)
		var rawPerims []map[string]any
		if body, err := gcpRESTGet(perimURL, token); err == nil {
			var wrapper map[string]any
			if json.Unmarshal(body, &wrapper) == nil {
				for _, sp := range asSlice(wrapper["servicePerimeters"]) {
					rawPerims = append(rawPerims, asMap(sp))
				}
			}
		}
		for _, sp := range rawPerims {
			p := parseVPCSCPerimeter(polName, sp)
			perimeters = append(perimeters, p)
			resources = append(resources, buildVPCSCResource(projectID, projectNumber, p))
		}
	}

	return projectNumber, labels, orgID, perimeters, resources
}

func parseVPCSCPerimeter(policyName string, sp map[string]any) VPCSCPerimeter {
	fullName := asString(sp["name"])
	shortName := lastSegment(fullName)
	title := asString(sp["title"])
	if title == "" {
		title = shortName
	}
	pType := asString(sp["perimeterType"])
	if pType == "" {
		pType = "PERIMETER_TYPE_REGULAR"
	}
	useDryRun := fmt.Sprintf("%v", sp["useExplicitDryRunSpec"]) == "true"

	statusMap := asMap(sp["status"])
	specMap := asMap(sp["spec"])

	enforcedProjs := toStringSlice(statusMap["resources"])
	enforcedSvcs := toStringSlice(statusMap["restrictedServices"])
	dryRunProjs := toStringSlice(specMap["resources"])
	dryRunSvcs := toStringSlice(specMap["restrictedServices"])

	vpcAccess := toStringSlice(asMap(statusMap["vpcAccessibleServices"])["allowedServices"])
	if len(vpcAccess) == 0 {
		vpcAccess = toStringSlice(asMap(specMap["vpcAccessibleServices"])["allowedServices"])
	}

	ingressCount := len(asSlice(statusMap["ingressPolicies"]))
	egressCount := len(asSlice(statusMap["egressPolicies"]))
	if ingressCount == 0 && egressCount == 0 {
		ingressCount = len(asSlice(specMap["ingressPolicies"]))
		egressCount = len(asSlice(specMap["egressPolicies"]))
	}

	mode := "ENFORCED"
	if len(enforcedSvcs) == 0 && (useDryRun || len(dryRunSvcs) > 0) {
		mode = "DRY-RUN"
	} else if len(enforcedSvcs) > 0 && useDryRun && len(dryRunSvcs) > 0 {
		mode = "ENFORCED+DRY-RUN"
	}

	return VPCSCPerimeter{
		Name:                  shortName,
		Title:                 title,
		PolicyName:            policyName,
		Type:                  pType,
		Mode:                  mode,
		EnforcedProjects:      enforcedProjs,
		DryRunProjects:        dryRunProjs,
		EnforcedServices:      enforcedSvcs,
		DryRunServices:        dryRunSvcs,
		VPCAccessibleServices: vpcAccess,
		IngressRulesCount:     ingressCount,
		EgressRulesCount:      egressCount,
		Description:           asString(sp["description"]),
	}
}

func toStringSlice(v any) []string {
	var out []string
	for _, item := range asSlice(v) {
		if s := asString(item); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func buildVPCSCResource(projectID, projectNumber string, p VPCSCPerimeter) GCPResource {
	risk := RiskHealthy
	status := "VPC-SC " + p.Mode
	if p.Mode == "DRY-RUN" {
		risk = RiskHigh
		status = "VPC-SC DRY-RUN ONLY"
	}
	svcs := p.EnforcedServices
	if len(svcs) == 0 {
		svcs = p.DryRunServices
	}
	svcList := strings.Join(svcs, ", ")
	if svcList == "" {
		svcList = "none"
	}
	tfName := sanitizeTFName(p.Name)
	projRef := "projects/" + projectNumber
	if projectNumber == "" {
		projRef = "projects/" + projectID
	}

	var quotedSvcs []string
	for _, s := range svcs {
		quotedSvcs = append(quotedSvcs, fmt.Sprintf("%q", s))
	}

	hcl := fmt.Sprintf(`# 1:1 Reverse-Engineered VPC Service Controls Perimeter
# Import command: terraform import google_access_context_manager_service_perimeter.%s %s/servicePerimeters/%s

resource "google_access_context_manager_service_perimeter" %q {
  parent         = %q
  name           = "%s/servicePerimeters/%s"
  title          = %q
  perimeter_type = %q

  status {
    resources = [%q]
    restricted_services = [%s]
  }
}`, tfName, p.PolicyName, p.Name, tfName, p.PolicyName, p.PolicyName, p.Name, p.Title, p.Type, projRef, strings.Join(quotedSvcs, ", "))

	return GCPResource{
		ID:       "vpcsc-" + p.Name,
		Name:     "🛡️ VPC-SC: " + p.Title,
		Category: CatNetworkVPC,
		Kind:     "VPC-SC Perimeter (" + p.Mode + ")",
		Region:   "org-perimeter",
		Status:   status,
		Risk:     risk,
		Summary:  fmt.Sprintf("Mode: %s • Restricted APIs (%d): %s • Ingress: %d / Egress: %d", p.Mode, len(svcs), svcList, p.IngressRulesCount, p.EgressRulesCount),
		Metrics: map[string]string{
			"1. Perimeter Name":      p.Name,
			"2. Enforcement Mode":    p.Mode,
			"3. Access Policy":       p.PolicyName,
			"4. Restricted Services": svcList,
			"5. Ingress / Egress":    fmt.Sprintf("%d ingress rule(s) / %d egress rule(s)", p.IngressRulesCount, p.EgressRulesCount),
			"6. Protected Projects":  fmt.Sprintf("%d enforced / %d dry-run", len(p.EnforcedProjects), len(p.DryRunProjects)),
		},
		TerraformHCL: hcl,
		GcloudCmd:    fmt.Sprintf("gcloud access-context-manager perimeters describe %s --policy=%s --format=json", p.Name, lastSegment(p.PolicyName)),
		AIInsight:    fmt.Sprintf("VPC Service Controls Perimeter '%s' (%s). Restricted APIs: %s. Press [c] to inspect cross-correlated workloads inside/outside this perimeter.", p.Title, p.Mode, svcList),
	}
}

type iamAgg struct {
	roles      []string
	maxGranted int
	minUsed    int
	riskPerms  []string
	risk       RiskLevel
}

// BuildCrossCorrelations correlates EVERY resource in ProjectState across all 4 axes:
// Terraform (IaC & drift) ↔ VPC-SC (data exfiltration perimeter) ↔ IAM (blast radius & shared SA) ↔ Cost (FinOps impact).
func BuildCrossCorrelations(state *ProjectState, tfDir string) {
	if state == nil {
		return
	}
	tfIndex := ScanLocalTerraform(tfDir)
	state.TFDir = tfDir

	// 1. Index live IAM bindings by normalized principal so workloads correlate directly with live IAM policy.
	iamByPrincipal := make(map[string]*iamAgg)
	for i := range state.Resources {
		r := &state.Resources[i]
		if r.Category != CatIAMZero || r.IAMInfo == nil || strings.HasPrefix(r.ID, "iam-security-posture-") {
			continue
		}
		key := normalizePrincipal(r.IAMInfo.Principal)
		agg, ok := iamByPrincipal[key]
		if !ok {
			agg = &iamAgg{risk: RiskHealthy, minUsed: r.IAMInfo.UsedPermsCount}
			iamByPrincipal[key] = agg
		}
		agg.roles = appendUniqueStr(agg.roles, r.IAMInfo.Role)
		if r.IAMInfo.GrantedPermsCount > agg.maxGranted {
			agg.maxGranted = r.IAMInfo.GrantedPermsCount
		}
		if r.IAMInfo.UsedPermsCount > 0 && (agg.minUsed == 0 || r.IAMInfo.UsedPermsCount < agg.minUsed) {
			agg.minUsed = r.IAMInfo.UsedPermsCount
		}
		for _, up := range r.IAMInfo.UnusedRiskPerms {
			agg.riskPerms = appendUniqueStr(agg.riskPerms, up)
		}
		if riskWeight(r.Risk) > riskWeight(agg.risk) {
			agg.risk = r.Risk
		}
	}

	// 2. Build map of shared Service Accounts across non-IAM resources to detect lateral movement chains.
	resourcesBySA := make(map[string][]*GCPResource)
	for i := range state.Resources {
		r := &state.Resources[i]
		if isSyntheticOverviewCard(r) || r.Category == CatIAMZero {
			continue
		}
		if sa := normalizePrincipal(r.ServiceAcct); sa != "" && sa != "default" {
			resourcesBySA[sa] = append(resourcesBySA[sa], r)
		}
	}

	totalBill := state.TotalMonthly
	if totalBill < 1.0 {
		totalBill = 1.0
	}

	summary := CorrelationSummary{}
	switch {
	case tfIndex.StateFound && tfIndex.HCLFilesFound > 0:
		summary.LocalTFSource = fmt.Sprintf("terraform.tfstate + %d .tf file(s) in %s", tfIndex.HCLFilesFound, tfDir)
	case tfIndex.StateFound:
		summary.LocalTFSource = fmt.Sprintf("terraform.tfstate in %s", tfDir)
	case tfIndex.HCLFilesFound > 0:
		summary.LocalTFSource = fmt.Sprintf("%d .tf file(s) in %s (no local tfstate)", tfIndex.HCLFilesFound, tfDir)
	default:
		summary.LocalTFSource = "No local .tf/tfstate detected (clickops heuristic + reverse-TF ready; pass --tf-dir)"
	}

	var matrix []ResourceCorrelation
	corrMap := make(map[string]*ResourceCorrelation)
	sharedChainsSeen := make(map[string]bool)

	for i := range state.Resources {
		r := &state.Resources[i]
		if isSyntheticOverviewCard(r) {
			continue
		}

		// Axis 1: Terraform correlation
		tfCorr := correlateTerraform(state.ProjectID, r, tfIndex)

		// Axis 2: VPC-SC correlation
		vpcscCorr := correlateVPCSC(state, r)

		// Axis 3: IAM correlation
		iamCorr := correlateIAM(r, iamByPrincipal, resourcesBySA)

		// Axis 4: Cost correlation (resource + correlated peer chain)
		chainCost := r.MonthlyCost
		chainWaste := r.WasteAmount
		var peers []string
		if sa := normalizePrincipal(r.ServiceAcct); sa != "" {
			for _, peer := range resourcesBySA[sa] {
				if peer.ID == r.ID {
					continue
				}
				peers = append(peers, fmt.Sprintf("%s (%s)", peer.Name, peer.Kind))
				chainCost += peer.MonthlyCost
				chainWaste += peer.WasteAmount
			}
			if len(peers) > 0 && (iamCorr.Risk == RiskCritical || iamCorr.Risk == RiskHigh) {
				sharedChainsSeen[sa] = true
			}
		}
		sharePct := (r.MonthlyCost / totalBill) * 100.0
		if sharePct > 100.0 {
			sharePct = 100.0
		}
		costSummary := fmt.Sprintf("$%.0f/mo (%.1f%% of bill)", r.MonthlyCost, sharePct)
		if r.WasteAmount > 0 {
			costSummary += fmt.Sprintf(" • Waste -$%.0f/mo", r.WasteAmount)
		}
		if len(peers) > 0 && chainCost > r.MonthlyCost {
			costSummary += fmt.Sprintf(" • SA Chain $%.0f/mo", chainCost)
		}
		costCorr := CostCorrelation{
			MonthlyCost:      r.MonthlyCost,
			WasteAmount:      r.WasteAmount,
			ShareOfBillPct:   sharePct,
			ChainMonthlyCost: chainCost,
			ChainWasteAmount: chainWaste,
			Summary:          costSummary,
		}

		// Multi-Axis Toxic Combination Detection
		toxics, score := evaluateToxicCombinations(r, tfCorr, vpcscCorr, iamCorr, costCorr)
		corrRisk := scoreToRisk(score, r.Risk)

		graph := buildCorrelationASCII(state.ProjectID, r, tfCorr, vpcscCorr, iamCorr, costCorr, toxics)
		unifiedTF := buildUnifiedRemediationHCL(state, r, tfCorr, vpcscCorr, iamCorr)

		rc := ResourceCorrelation{
			ResourceID:          r.ID,
			ResourceName:        r.Name,
			Category:            r.Category,
			Kind:                r.Kind,
			Region:              r.Region,
			Terraform:           tfCorr,
			VPCSC:               vpcscCorr,
			IAM:                 iamCorr,
			Cost:                costCorr,
			ToxicCombos:         toxics,
			PeerResources:       peers,
			CompositeScore:      score,
			Risk:                corrRisk,
			CorrelationGraph:    graph,
			UnifiedTerraformHCL: unifiedTF,
		}

		r.Correlation = &rc
		matrix = append(matrix, rc)

		// Update summary counters
		summary.TotalResources++
		switch tfCorr.Status {
		case "MANAGED":
			summary.ManagedTF++
		case "DRIFTED":
			summary.DriftedTF++
		case "DECLARED":
			summary.DeclaredTF++
		default:
			summary.UnmanagedTF++
		}
		switch vpcscCorr.Status {
		case "ENFORCED":
			summary.VPCSCEnforced++
		case "DRY-RUN":
			summary.VPCSCDryRun++
		case "UNPROTECTED":
			summary.VPCSCUnprotected++
		}
		if iamCorr.Risk == RiskCritical || iamCorr.Risk == RiskHigh {
			summary.IAMToxicIdentities++
		}
		summary.ToxicComboCount += len(toxics)
		summary.CorrelatedMonthlyCost += r.MonthlyCost
		summary.CorrelatedWaste += r.WasteAmount
	}

	summary.SharedIdentityChains = len(sharedChainsSeen)

	// Sort Cross-Correlation Matrix by composite cross-axis risk score (most severe multi-domain chains first)
	sort.SliceStable(matrix, func(i, j int) bool {
		if matrix[i].CompositeScore != matrix[j].CompositeScore {
			return matrix[i].CompositeScore > matrix[j].CompositeScore
		}
		if len(matrix[i].ToxicCombos) != len(matrix[j].ToxicCombos) {
			return len(matrix[i].ToxicCombos) > len(matrix[j].ToxicCombos)
		}
		return matrix[i].Cost.MonthlyCost > matrix[j].Cost.MonthlyCost
	})

	for i := range matrix {
		corrMap[matrix[i].ResourceID] = &matrix[i]
	}
	// Re-link resource pointers to stable slice entries in state.CorrelationMatrix
	state.CorrelationMatrix = matrix
	state.Correlations = corrMap
	state.CorrelationSummary = summary
	for i := range state.Resources {
		if rc, ok := corrMap[state.Resources[i].ID]; ok {
			state.Resources[i].Correlation = rc
		}
	}
}

func isSyntheticOverviewCard(r *GCPResource) bool {
	return strings.HasPrefix(r.ID, "finops-billing-account-") ||
		strings.HasPrefix(r.ID, "finops-billing-overview") ||
		strings.HasPrefix(r.ID, "iam-security-posture-")
}

func normalizePrincipal(p string) string {
	p = strings.TrimSpace(strings.ToLower(p))
	p = strings.TrimPrefix(p, "serviceaccount:")
	p = strings.TrimPrefix(p, "user:")
	p = strings.TrimPrefix(p, "group:")
	return p
}

func appendUniqueStr(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

func riskWeight(r RiskLevel) int {
	switch r {
	case RiskCritical:
		return 5
	case RiskHigh:
		return 4
	case RiskMedium:
		return 3
	case RiskLow:
		return 2
	default:
		return 1
	}
}

func scoreToRisk(score int, baseRisk RiskLevel) RiskLevel {
	switch {
	case score >= 75:
		return RiskCritical
	case score >= 50:
		return RiskHigh
	case score >= 28:
		return RiskMedium
	case score >= 12:
		return RiskLow
	default:
		if riskWeight(baseRisk) >= riskWeight(RiskMedium) {
			return baseRisk
		}
		return RiskHealthy
	}
}

func correlateTerraform(projectID string, r *GCPResource, idx *LocalTerraformIndex) TerraformCorrelation {
	tfTypes := expectedTerraformTypes(r)
	normName := normalizeResourceName(r.Name)
	defaultType := "google_project_service"
	if len(tfTypes) > 0 {
		defaultType = tfTypes[0]
	}
	defaultAddr := fmt.Sprintf("%s.%s", defaultType, sanitizeTFName(normName))
	importCmd := extractImportHint(r.TerraformHCL, defaultAddr, projectID, normName)

	// 1. Check local terraform.tfstate / *.tf files when present
	if idx != nil && (idx.StateFound || idx.HCLFilesFound > 0) {
		var matched *localTFEntry
		for _, t := range tfTypes {
			if e, ok := idx.ByTypeAndName[t+"|"+normName]; ok {
				cp := e
				matched = &cp
				break
			}
		}
		if matched == nil {
			if e, ok := idx.ByNameOnly[normName]; ok {
				cp := e
				matched = &cp
			}
		}
		if matched != nil {
			if matched.InState {
				drifts := detectLiveVsStateDrift(r, matched.Attributes)
				if len(drifts) > 0 {
					return TerraformCorrelation{
						Status:      "DRIFTED",
						Address:     matched.Address,
						SourceFile:  matched.SourceFile,
						DriftFields: drifts,
						ImportCmd:   importCmd,
						Summary:     fmt.Sprintf("DRIFTED (%s): %s", matched.Address, strings.Join(drifts, "; ")),
					}
				}
				return TerraformCorrelation{
					Status:     "MANAGED",
					Address:    matched.Address,
					SourceFile: matched.SourceFile,
					ImportCmd:  importCmd,
					Summary:    fmt.Sprintf("MANAGED in %s (%s)", matched.SourceFile, matched.Address),
				}
			}
			return TerraformCorrelation{
				Status:     "DECLARED",
				Address:    matched.Address,
				SourceFile: matched.SourceFile,
				ImportCmd:  importCmd,
				Summary:    fmt.Sprintf("DECLARED in %s (no local tfstate match)", matched.SourceFile),
			}
		}
		return TerraformCorrelation{
			Status:    "UNMANAGED",
			Address:   defaultAddr + " (missing)",
			ImportCmd: importCmd,
			Summary:   "UNMANAGED (ClickOps) — absent from local Terraform state/HCL",
		}
	}

	// 2. If resource already has pre-annotated drift/IaC telemetry (e.g. demo mode or audit correlation), respect it.
	if r.Correlation != nil && r.Correlation.Terraform.Status != "" {
		tc := r.Correlation.Terraform
		if tc.ImportCmd == "" {
			tc.ImportCmd = importCmd
		}
		return tc
	}

	// 3. No local --tf-dir provided: flag as UNMANAGED/UNVERIFIED with ready-to-import Reverse-TF address.
	return TerraformCorrelation{
		Status:    "UNMANAGED",
		Address:   defaultAddr,
		ImportCmd: importCmd,
		Summary:   fmt.Sprintf("UNMANAGED / Unverified IaC — press [t]/[w] for 1:1 HCL + import (%s)", defaultAddr),
	}
}

func extractImportHint(hcl, fallbackAddr, projectID, normName string) string {
	for _, line := range strings.Split(hcl, "\n") {
		if idx := strings.Index(line, "terraform import "); idx >= 0 {
			return strings.TrimSpace(line[idx:])
		}
	}
	return fmt.Sprintf("terraform import %s projects/%s/%s", fallbackAddr, projectID, normName)
}

func detectLiveVsStateDrift(r *GCPResource, attrs map[string]any) []string {
	if len(attrs) == 0 {
		return nil
	}
	var drifts []string
	// GCS bucket public access prevention drift
	if r.Category == CatStorageSQL && strings.Contains(strings.ToLower(r.Kind), "bucket") {
		tfPAP := strings.ToLower(asString(attrs["public_access_prevention"]))
		livePublic := strings.Contains(strings.ToUpper(r.Status), "PUBLIC") || strings.Contains(strings.ToUpper(r.Summary), "ALLUSERS")
		if tfPAP == "enforced" && livePublic {
			drifts = append(drifts, "public_access_prevention (TF=enforced vs LIVE=PUBLIC/allUsers)")
		}
	}
	// VPC Firewall disabled / source_ranges drift
	if r.Category == CatNetworkVPC && !strings.HasPrefix(r.ID, "vpcsc-") {
		tfDisabled := fmt.Sprintf("%v", attrs["disabled"]) == "true"
		liveDisabled := strings.Contains(r.Status, "DISABLED") || strings.Contains(r.Status, "BLOCKED")
		if tfDisabled != liveDisabled {
			drifts = append(drifts, fmt.Sprintf("disabled (TF=%v vs LIVE=%v)", tfDisabled, liveDisabled))
		}
		if strings.Contains(r.Status, "0.0.0.0/0") {
			srRaw, _ := json.Marshal(attrs["source_ranges"])
			if !strings.Contains(string(srRaw), "0.0.0.0/0") {
				drifts = append(drifts, "source_ranges (LIVE opened to 0.0.0.0/0 outside Terraform)")
			}
		}
	}
	// Cloud Run Service Account / Plaintext secret drift
	if r.Category == CatCloudRun && r.ServiceAcct != "" {
		if tmplSlice := asSlice(attrs["template"]); len(tmplSlice) > 0 {
			tfSA := asString(asMap(tmplSlice[0])["service_account"])
			if tfSA != "" && normalizePrincipal(tfSA) != normalizePrincipal(r.ServiceAcct) {
				drifts = append(drifts, fmt.Sprintf("service_account (TF=%s vs LIVE=%s)", tfSA, r.ServiceAcct))
			}
		}
	}
	// Compute VM machine_type drift
	if r.Category == CatGKECompute && strings.Contains(r.Kind, "VM") {
		tfMT := lastSegment(asString(attrs["machine_type"]))
		if tfMT != "" && !strings.Contains(strings.ToLower(r.Kind+" "+r.Summary), strings.ToLower(tfMT)) {
			drifts = append(drifts, fmt.Sprintf("machine_type (TF=%s vs LIVE=%s)", tfMT, r.Kind))
		}
	}
	return drifts
}

func correlateVPCSC(state *ProjectState, r *GCPResource) VPCSCCorrelation {
	apiSvc := ResourceAPIService(r)
	if apiSvc == "" || apiSvc == "cloudbilling.googleapis.com" {
		return VPCSCCorrelation{
			APIService:       apiSvc,
			Status:           "N/A",
			ExfiltrationRisk: RiskHealthy,
			Summary:          "Not a VPC-SC restricted data-plane API",
		}
	}
	if strings.HasPrefix(r.ID, "vpcsc-") {
		mode := "ENFORCED"
		risk := RiskHealthy
		if strings.Contains(r.Status, "DRY-RUN") {
			mode = "DRY-RUN"
			risk = RiskHigh
		}
		return VPCSCCorrelation{
			APIService:       apiSvc,
			Status:           mode,
			PerimeterName:    r.Name,
			ExfiltrationRisk: risk,
			Summary:          fmt.Sprintf("Perimeter itself (%s)", mode),
		}
	}

	projRefs := []string{
		"projects/" + state.ProjectID,
		state.ProjectID,
	}
	if state.ProjectNumber != "" {
		projRefs = append(projRefs, "projects/"+state.ProjectNumber, state.ProjectNumber)
	}

	var dryRunMatch *VPCSCPerimeter
	for i := range state.VPCSCPerimeters {
		p := &state.VPCSCPerimeters[i]
		if containsAny(p.EnforcedProjects, projRefs) && containsExact(p.EnforcedServices, apiSvc) {
			return VPCSCCorrelation{
				APIService:       apiSvc,
				Status:           "ENFORCED",
				PerimeterName:    p.Title,
				IngressRules:     p.IngressRulesCount,
				EgressRules:      p.EgressRulesCount,
				ExfiltrationRisk: RiskHealthy,
				Summary:          fmt.Sprintf("ENFORCED in '%s' (%s protected; %d in / %d out rules)", p.Title, apiSvc, p.IngressRulesCount, p.EgressRulesCount),
			}
		}
		if containsAny(p.DryRunProjects, projRefs) && containsExact(p.DryRunServices, apiSvc) {
			dryRunMatch = p
		}
	}

	if dryRunMatch != nil {
		return VPCSCCorrelation{
			APIService:       apiSvc,
			Status:           "DRY-RUN",
			PerimeterName:    dryRunMatch.Title,
			IngressRules:     dryRunMatch.IngressRulesCount,
			EgressRules:      dryRunMatch.EgressRulesCount,
			ExfiltrationRisk: RiskHigh,
			Summary:          fmt.Sprintf("DRY-RUN ONLY in '%s' (%s exfiltration logged, NOT blocked!)", dryRunMatch.Title, apiSvc),
		}
	}

	exfilRisk := RiskHigh
	if apiSvc == "storage.googleapis.com" || apiSvc == "secretmanager.googleapis.com" || apiSvc == "sqladmin.googleapis.com" || apiSvc == "aiplatform.googleapis.com" {
		exfilRisk = RiskCritical
	} else if apiSvc == "iam.googleapis.com" {
		exfilRisk = RiskMedium
	}
	return VPCSCCorrelation{
		APIService:       apiSvc,
		Status:           "UNPROTECTED",
		PerimeterName:    "NONE",
		ExfiltrationRisk: exfilRisk,
		Summary:          fmt.Sprintf("OUTSIDE VPC-SC (%s not in any enforced perimeter — data exfiltration possible)", apiSvc),
	}
}

func containsAny(haystack, needles []string) bool {
	for _, h := range haystack {
		hl := strings.ToLower(strings.TrimSpace(h))
		for _, n := range needles {
			if hl == strings.ToLower(strings.TrimSpace(n)) {
				return true
			}
		}
	}
	return false
}

func containsExact(haystack []string, needle string) bool {
	nl := strings.ToLower(strings.TrimSpace(needle))
	for _, h := range haystack {
		if strings.ToLower(strings.TrimSpace(h)) == nl {
			return true
		}
	}
	return false
}

func correlateIAM(r *GCPResource, iamByPrincipal map[string]*iamAgg, resourcesBySA map[string][]*GCPResource) IAMCorrelation {
	principal := r.ServiceAcct
	if principal == "" && r.IAMInfo != nil {
		principal = r.IAMInfo.Principal
	}
	if principal == "" {
		// Check for public bucket or agent SA embedded in metrics
		if r.Metrics != nil {
			if pub, ok := r.Metrics["Public Access"]; ok && strings.Contains(strings.ToUpper(pub), "ALLUSERS") {
				principal = "allUsers (Public Bucket IAM)"
			} else if agentSA, ok := r.Metrics["Agent SA Role"]; ok && agentSA != "" {
				principal = "vertex-agent-sa (" + agentSA + ")"
			}
		}
	}
	if principal == "" {
		principal = "Project-Inherited IAM"
	}

	corr := IAMCorrelation{
		Principal: principal,
		Risk:      RiskHealthy,
	}

	// Merge inline resource IAMInfo if present
	if r.IAMInfo != nil {
		corr.EffectiveRoles = appendUniqueStr(corr.EffectiveRoles, r.IAMInfo.Role)
		corr.GrantedPermsCount = r.IAMInfo.GrantedPermsCount
		corr.UsedPermsCount = r.IAMInfo.UsedPermsCount
		corr.Risk = r.IAMInfo.Risk
	}

	// Merge project-level IAM bindings matching this resource's Service Account
	normP := normalizePrincipal(principal)
	if agg, ok := iamByPrincipal[normP]; ok {
		for _, role := range agg.roles {
			corr.EffectiveRoles = appendUniqueStr(corr.EffectiveRoles, role)
		}
		if agg.maxGranted > corr.GrantedPermsCount {
			corr.GrantedPermsCount = agg.maxGranted
		}
		if corr.UsedPermsCount == 0 {
			corr.UsedPermsCount = agg.minUsed
		}
		if riskWeight(agg.risk) > riskWeight(corr.Risk) {
			corr.Risk = agg.risk
		}
	}

	// Shared SA peers (lateral movement blast radius across services!)
	if peers := resourcesBySA[normP]; len(peers) > 1 {
		for _, p := range peers {
			if p.ID != r.ID {
				corr.SharedWith = append(corr.SharedWith, p.Name)
			}
		}
	}

	// Evaluate IAM risk flags
	lowerP := strings.ToLower(principal)
	rolesJoined := strings.ToLower(strings.Join(corr.EffectiveRoles, " "))
	combinedText := strings.ToLower(r.Status + " " + r.Summary + " " + rolesJoined)

	if strings.Contains(lowerP, "-compute@developer.gserviceaccount.com") || lowerP == "default-compute-sa" {
		corr.RiskFlags = append(corr.RiskFlags, "Default Compute SA")
		if riskWeight(corr.Risk) < riskWeight(RiskHigh) {
			corr.Risk = RiskHigh
		}
	}
	if strings.Contains(rolesJoined, "roles/owner") {
		corr.RiskFlags = append(corr.RiskFlags, "roles/owner (7,410 perms)")
		corr.Risk = RiskCritical
	}
	if strings.Contains(rolesJoined, "roles/editor") {
		corr.RiskFlags = append(corr.RiskFlags, "roles/editor (6,842 perms)")
		corr.Risk = RiskCritical
	}
	if strings.Contains(combinedText, "allusers") || strings.Contains(lowerP, "allusers") {
		corr.RiskFlags = append(corr.RiskFlags, "PUBLIC allUsers")
		corr.Risk = RiskCritical
	}
	if strings.Contains(combinedText, "storage.admin") {
		corr.RiskFlags = append(corr.RiskFlags, "roles/storage.admin")
		if riskWeight(corr.Risk) < riskWeight(RiskHigh) {
			corr.Risk = RiskHigh
		}
	}
	if strings.Contains(combinedText, "json key") || strings.Contains(combinedText, "static") {
		corr.RiskFlags = append(corr.RiskFlags, "Static SA JSON Key")
		if riskWeight(corr.Risk) < riskWeight(RiskHigh) {
			corr.Risk = RiskHigh
		}
	}
	if strings.Contains(combinedText, "workload identity") && strings.Contains(combinedText, "disabled") {
		corr.RiskFlags = append(corr.RiskFlags, "GKE Workload Identity OFF")
		if riskWeight(corr.Risk) < riskWeight(RiskHigh) {
			corr.Risk = RiskHigh
		}
	}
	if len(corr.SharedWith) > 0 {
		corr.RiskFlags = append(corr.RiskFlags, fmt.Sprintf("Shared SA (%d peer workloads)", len(corr.SharedWith)))
	}

	if corr.GrantedPermsCount > 0 && corr.GrantedPermsCount > corr.UsedPermsCount {
		corr.ExcessPct = 100.0 * float64(corr.GrantedPermsCount-corr.UsedPermsCount) / float64(corr.GrantedPermsCount)
	}

	if len(corr.RiskFlags) > 0 {
		corr.Summary = strings.Join(corr.RiskFlags, " • ")
	} else if len(corr.EffectiveRoles) > 0 {
		corr.Summary = fmt.Sprintf("Scoped: %s", strings.Join(corr.EffectiveRoles, ", "))
	} else {
		corr.Summary = "Scoped / Dedicated Identity"
	}

	return corr
}

func evaluateToxicCombinations(r *GCPResource, tf TerraformCorrelation, vpcsc VPCSCCorrelation, iam IAMCorrelation, cost CostCorrelation) ([]ToxicCombination, int) {
	var combos []ToxicCombination
	score := 0

	// Baseline points per axis
	switch tf.Status {
	case "DRIFTED":
		score += 22
	case "UNMANAGED":
		score += 14
	case "DECLARED":
		score += 6
	}
	switch vpcsc.Status {
	case "UNPROTECTED":
		if vpcsc.ExfiltrationRisk == RiskCritical {
			score += 26
		} else {
			score += 16
		}
	case "DRY-RUN":
		score += 18
	}
	switch iam.Risk {
	case RiskCritical:
		score += 30
	case RiskHigh:
		score += 20
	case RiskMedium:
		score += 10
	}
	if cost.WasteAmount >= 500 || cost.MonthlyCost >= 1500 {
		score += 15
	} else if cost.WasteAmount >= 100 || cost.MonthlyCost >= 300 {
		score += 9
	} else if cost.WasteAmount > 0 {
		score += 4
	}

	isPublic := strings.Contains(strings.ToLower(r.Status+" "+r.Summary), "public") ||
		strings.Contains(r.Status+" "+r.Summary, "0.0.0.0/0") ||
		strings.Contains(strings.ToLower(r.Summary), "ingress: all") ||
		strings.Contains(strings.ToLower(iam.Summary), "allusers")

	// TC-1: Full 4-Axis Data Exfiltration & Blast-Radius Chain
	if (vpcsc.Status == "UNPROTECTED" || vpcsc.Status == "DRY-RUN") &&
		(iam.Risk == RiskCritical || iam.Risk == RiskHigh) &&
		(tf.Status == "DRIFTED" || tf.Status == "UNMANAGED") {
		score += 18
		combos = append(combos, ToxicCombination{
			ID:       "TC-EXFIL-4AXIS",
			Severity: RiskCritical,
			Title:    "4-Axis Exfiltration Chain (No VPC-SC Enforcement × Over-Privileged IAM × IaC Drift)",
			Axes:     []string{"Terraform", "VPC-SC", "IAM", "Cost"},
			Description: fmt.Sprintf("%s (%s) is %s in Terraform, %s under VPC-SC (%s), and bound to risky IAM (%s) while burning $%.0f/mo.",
				r.Name, r.Kind, tf.Status, vpcsc.Status, vpcsc.APIService, iam.Summary, cost.MonthlyCost),
			Remediation: "Enforce VPC-SC perimeter for " + vpcsc.APIService + ", downgrade IAM to least-privilege custom role, and reconcile Terraform state ([t]/[w]).",
		})
	}

	// TC-2: Public Exposure + Missing VPC-SC Enforcement
	if isPublic && (vpcsc.Status == "UNPROTECTED" || vpcsc.Status == "DRY-RUN") {
		score += 12
		combos = append(combos, ToxicCombination{
			ID:       "TC-PUBLIC-VPCSC",
			Severity: RiskCritical,
			Title:    "Public Internet Exposure Without Enforced VPC-SC Boundary",
			Axes:     []string{"VPC-SC", "IAM", "Network"},
			Description: fmt.Sprintf("%s is exposed externally/publicly while %s is %s in VPC-SC.",
				r.Name, vpcsc.APIService, vpcsc.Status),
			Remediation: "Restrict public ingress/allUsers, lock SSH/network to IAP (35.235.240.0/20), and move " + vpcsc.APIService + " into an ENFORCED VPC-SC perimeter.",
		})
	}

	// TC-3: Shared Service Account Lateral Movement Chain
	if len(iam.SharedWith) > 0 && (iam.Risk == RiskCritical || iam.Risk == RiskHigh) {
		score += 12
		combos = append(combos, ToxicCombination{
			ID:       "TC-SHARED-SA",
			Severity: RiskHigh,
			Title:    fmt.Sprintf("Cross-Service Lateral Movement via Shared SA (%d peers)", len(iam.SharedWith)),
			Axes:     []string{"IAM", "Cost", "Terraform"},
			Description: fmt.Sprintf("Principal %s is shared with [%s] (combined chain spend $%.0f/mo); compromising one workload compromises all peers.",
				iam.Principal, strings.Join(iam.SharedWith, ", "), cost.ChainMonthlyCost),
			Remediation: "Mint dedicated per-workload Service Accounts in Terraform so compromise cannot pivot across services.",
		})
	}

	// TC-4: High-Burn / High-Waste ClickOps or Drifted Resource (Terraform × Cost)
	if (tf.Status == "DRIFTED" || tf.Status == "UNMANAGED") && (cost.WasteAmount >= 100 || cost.MonthlyCost >= 500) {
		score += 8
		combos = append(combos, ToxicCombination{
			ID:       "TC-CLICKOPS-COST",
			Severity: RiskHigh,
			Title:    fmt.Sprintf("High-Spend IaC Drift / ClickOps ($%.0f/mo burn, -$%.0f/mo waste)", cost.MonthlyCost, cost.WasteAmount),
			Axes:     []string{"Terraform", "Cost"},
			Description: fmt.Sprintf("%s accounts for %.1f%% of monthly bill ($%.0f/mo) with -$%.0f/mo waste while Terraform status is %s.",
				r.Name, cost.ShareOfBillPct, cost.MonthlyCost, cost.WasteAmount, tf.Status),
			Remediation: "Import/reconcile resource into Terraform ([t]/[w]) and apply FinOps scaling/caching/lifecycle optimization.",
		})
	}

	// TC-5: VPC-SC Dry-Run False Security Posture
	if vpcsc.Status == "DRY-RUN" && len(combos) == 0 {
		combos = append(combos, ToxicCombination{
			ID:          "TC-VPCSC-DRYRUN",
			Severity:    RiskHigh,
			Title:       "VPC-SC Dry-Run Only (Audit-Only, Zero Exfiltration Enforcement)",
			Axes:        []string{"VPC-SC", "Terraform"},
			Description: fmt.Sprintf("%s (%s) is listed only in dry-run perimeter '%s'; API exfiltration is logged but permitted.", r.Name, vpcsc.APIService, vpcsc.PerimeterName),
			Remediation: "Promote perimeter spec to enforced status in Terraform after validating dry-run violation logs.",
		})
	}

	if score > 100 {
		score = 100
	}
	return combos, score
}

func buildCorrelationASCII(projectID string, r *GCPResource, tf TerraformCorrelation, vpcsc VPCSCCorrelation, iam IAMCorrelation, cost CostCorrelation, toxics []ToxicCombination) []string {
	lines := []string{
		fmt.Sprintf("  [📦 Resource: %s (%s • %s)]  (Project: %s)", r.Name, r.Kind, r.Region, projectID),
		fmt.Sprintf("     ├── 🏗️  TERRAFORM : %-11s │ %s", tf.Status, tf.Address),
		fmt.Sprintf("     ├── 🛡️  VPC-SC    : %-11s │ API=%s │ Perimeter=%s", vpcsc.Status, vpcsc.APIService, vpcsc.PerimeterName),
		fmt.Sprintf("     ├── ◆  IAM       : %-11s │ %s (%s)", string(iam.Risk), iam.Principal, iam.Summary),
		fmt.Sprintf("     └── 💸 COST      : $%-9.0f/mo │ %.1f%% of bill │ Waste: -$%.0f/mo │ Chain: $%.0f/mo", cost.MonthlyCost, cost.ShareOfBillPct, cost.WasteAmount, cost.ChainMonthlyCost),
	}
	if len(iam.SharedWith) > 0 {
		lines = append(lines, fmt.Sprintf("         ↳ 🔀 LATERAL PEERS (Shared Identity): %s", strings.Join(iam.SharedWith, ", ")))
	}
	if len(toxics) > 0 {
		lines = append(lines, fmt.Sprintf("         ↳ 🔥 TOXIC COMBINATIONS DETECTED: %d multi-axis finding(s)", len(toxics)))
	}
	return lines
}

func buildUnifiedRemediationHCL(state *ProjectState, r *GCPResource, tf TerraformCorrelation, vpcsc VPCSCCorrelation, iam IAMCorrelation) string {
	var sb strings.Builder
	sb.WriteString("# ⬡ lazygcp Unified 4-Axis Cross-Correlated Terraform Patch (Terraform ↔ VPC-SC ↔ IAM ↔ Cost)\n")
	sb.WriteString(fmt.Sprintf("# Target: %s (%s) in project %s\n", r.Name, r.Kind, state.ProjectID))
	sb.WriteString(fmt.Sprintf("# Axis Status: TF=%s | VPC-SC=%s (%s) | IAM=%s | Cost=$%.0f/mo (Waste -$%.0f/mo)\n\n",
		tf.Status, vpcsc.Status, vpcsc.APIService, string(iam.Risk), r.MonthlyCost, r.WasteAmount))

	if strings.TrimSpace(r.TerraformHCL) != "" {
		sb.WriteString("# --- [1/3] RESOURCE & IAM REMEDIATION ---\n")
		sb.WriteString(r.TerraformHCL)
		sb.WriteString("\n\n")
	}

	if vpcsc.Status == "UNPROTECTED" || vpcsc.Status == "DRY-RUN" {
		polName := "accessPolicies/ORG_ACCESS_POLICY_ID"
		if len(state.VPCSCPerimeters) > 0 && state.VPCSCPerimeters[0].PolicyName != "" {
			polName = state.VPCSCPerimeters[0].PolicyName
		}
		projRef := "projects/" + state.ProjectNumber
		if state.ProjectNumber == "" {
			projRef = "projects/" + state.ProjectID
		}
		perimTF := sanitizeTFName(state.ProjectID + "_enforced_perimeter")
		sb.WriteString("# --- [2/3] VPC SERVICE CONTROLS (ENFORCED PERIMETER GUARDRAIL) ---\n")
		sb.WriteString(fmt.Sprintf(`resource "google_access_context_manager_service_perimeter" %q {
  parent         = %q
  name           = "%s/servicePerimeters/%s"
  title          = "%s Enforced Data Perimeter"
  perimeter_type = "PERIMETER_TYPE_REGULAR"

  status {
    resources = [%q]
    restricted_services = [
      %q,
    ]
    vpc_accessible_services {
      enable_restriction = true
      allowed_services   = ["RESTRICTED-SERVICES"]
    }
  }
}
`, perimTF, polName, polName, perimTF, state.ProjectID, projRef, vpcsc.APIService))
	}

	if r.MonthlyCost >= 100 || r.WasteAmount > 0 {
		sb.WriteString("\n# --- [3/3] FINOPS BUDGET GUARDRAIL ---\n")
		sb.WriteString(fmt.Sprintf(`# Reconcile cost attribution ($%.0f/mo burn, -$%.0f/mo reclaimable waste) via billing budget & labels:
# labels = { "managed-by" = "terraform", "prod-unwritable" = "true", "cost-center" = %q }
`, r.MonthlyCost, r.WasteAmount, sanitizeTFName(r.Name)))
	}

	return strings.TrimSpace(sb.String())
}
