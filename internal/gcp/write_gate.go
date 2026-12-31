package gcp

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// WriteOpClass categorizes every potentially mutating or privileged operation across ALL GCP services
// so the Universal "Prod Unwritable" Gate covers the entire platform (not only Cloud SQL).
type WriteOpClass string

const (
	OpReadOnly           WriteOpClass = "READ_ONLY"
	OpMutateCloudRun     WriteOpClass = "CLOUD_RUN_MUTATION"
	OpMutateIAM          WriteOpClass = "IAM_POLICY_MUTATION"
	OpMutateComputeGKE   WriteOpClass = "COMPUTE_GKE_MUTATION"
	OpMutateStorageSQL   WriteOpClass = "SQL_STORAGE_MUTATION"
	OpMutateSecrets      WriteOpClass = "SECRET_ACCESS_OR_MUTATION"
	OpMutateNetworkVPCSC WriteOpClass = "VPC_FIREWALL_VPCSC_MUTATION"
	OpMutateVertexAI     WriteOpClass = "VERTEX_AI_MUTATION"
	OpMutateFinOps       WriteOpClass = "FINOPS_RESOURCE_DELETION"
	OpMutateAuditRevert  WriteOpClass = "AUDIT_ROLLBACK_MUTATION"
	OpInteractiveShell   WriteOpClass = "INTERACTIVE_WRITE_SHELL"
	OpProxyTunnel        WriteOpClass = "LOCAL_PROXY_TUNNEL"
)

// WriteAction describes a candidate operation evaluated by the Universal Prod Unwritable Gate.
type WriteAction struct {
	Category     ResourceCategory
	OpClass      WriteOpClass
	ResourceName string
	Description  string
	Command      string
}

// GateDecision is the result of evaluating a WriteAction against the Universal Prod Unwritable Gate.
type GateDecision struct {
	Allowed      bool
	OpClass      WriteOpClass
	Reason       string
	LockedBy     string
	CanUnlock    bool
	CoveredScope []string
}

// GateAuditEvent tracks every blocked attempt, break-glass unlock, and lock transition.
type GateAuditEvent struct {
	Timestamp time.Time
	EventType string // BLOCKED, UNLOCKED, LOCKED, AUTO_LOCKED, ALLOWED_BREAK_GLASS
	ProjectID string
	OpClass   WriteOpClass
	Resource  string
	Command   string
	Reason    string
	Actor     string
}

// WriteGateOptions configures how the Universal Prod Unwritable Gate initializes.
type WriteGateOptions struct {
	StrictReadOnly  bool
	AllowProdWrites bool
	BreakGlassTTL   time.Duration
}

// WriteGateState enforces universal read-only / "prod unwritable" protection across all GCP services.
type WriteGateState struct {
	mu               sync.Mutex
	ProjectID        string
	Actor            string
	StrictReadOnly   bool
	AutoProdLock     bool
	IsProd           bool
	ProdSignals      []string
	Locked           bool
	LockReason       string
	BreakGlassTTL    time.Duration
	BreakGlassUntil  time.Time
	BreakGlassReason string
	BlockedCount     int
	Events           []GateAuditEvent
	nowFn            func() time.Time
}

// CoveredWriteScopes lists every GCP service domain guarded by the Universal Prod Unwritable Gate.
var CoveredWriteScopes = []string{
	"Cloud Run & Functions (traffic shift, rollback, deploy, shell)",
	"IAM Policies & Service Accounts (policy revoke/add, key ops)",
	"GKE & Compute Engine VMs (SSH PTY, IAP setup, start/stop/kubectl)",
	"Cloud SQL & GCS Storage (SQL shell, GCS rm/cp, PAP/UBLA, Auth Proxy)",
	"Secret Manager & KMS (live secret payload decryption/unmask)",
	"VPC, Firewalls & VPC-SC (rule disable/update, perimeter mutations)",
	"Vertex AI & GenAI (endpoint & service API mutations)",
	"FinOps Waste Cleanup (persistent disk & static IP deletions)",
	"Audit Time-Machine (1-keystroke undo/revert CLI execution)",
}

// DefaultWriteGateOptions returns safe defaults, honoring environment overrides.
func DefaultWriteGateOptions() WriteGateOptions {
	ttl := 5 * time.Minute
	if raw := strings.TrimSpace(os.Getenv("LAZYGCP_BREAK_GLASS_TTL")); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			ttl = parsed
		}
	}
	strictRO := isEnvTruthy("LAZYGCP_READ_ONLY")
	return WriteGateOptions{
		StrictReadOnly:  strictRO,
		AllowProdWrites: false,
		BreakGlassTTL:   ttl,
	}
}

func isEnvTruthy(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// NewWriteGateState constructs a Universal Prod Unwritable Gate for the active GCP project.
func NewWriteGateState(projectID, actor string, labels map[string]string, opts WriteGateOptions) *WriteGateState {
	ttl := opts.BreakGlassTTL
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	g := &WriteGateState{
		ProjectID:      projectID,
		Actor:          actor,
		StrictReadOnly: opts.StrictReadOnly,
		AutoProdLock:   !opts.AllowProdWrites,
		BreakGlassTTL:  ttl,
		nowFn:          time.Now,
	}
	g.applyProjectPolicyLocked(projectID, labels)
	return g
}

func (g *WriteGateState) now() time.Time {
	if g.nowFn != nil {
		return g.nowFn()
	}
	return time.Now()
}

// DetectProdProject classifies whether a GCP project is production using project ID tokens,
// GCP project labels, and optional LAZYGCP_PROD_PATTERNS environment rules.
func DetectProdProject(projectID string, labels map[string]string) (bool, []string) {
	var signals []string
	lowerID := strings.ToLower(strings.TrimSpace(projectID))

	// Check explicit non-prod markers first so "nonprod" / "preprod" do not false-positive on "prod".
	nonProdTokens := map[string]bool{
		"nonprod": true, "non-prod": true, "preprod": true, "pre-prod": true,
		"staging": true, "stage": true, "stg": true, "dev": true, "devel": true,
		"sandbox": true, "sbx": true, "qa": true, "uat": true, "test": true, "lab": true,
	}

	// Explicit project labels always take precedence.
	for k, v := range labels {
		lk := strings.ToLower(strings.TrimSpace(k))
		lv := strings.ToLower(strings.TrimSpace(v))
		if (lk == "prod-unwritable" || lk == "write-lock" || lk == "read-only") && (lv == "true" || lv == "enforced" || lv == "1") {
			signals = append(signals, fmt.Sprintf("label:%s=%s", k, v))
		}
		if lk == "env" || lk == "environment" || lk == "tier" || lk == "stage" {
			if lv == "prod" || lv == "production" || lv == "prd" || lv == "live" {
				signals = append(signals, fmt.Sprintf("label:%s=%s", k, v))
			}
		}
	}

	// Tokenize project ID on '-', '_', '.', '/'
	tokens := strings.FieldsFunc(lowerID, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == '/'
	})
	hasExplicitNonProd := false
	for _, tok := range tokens {
		if nonProdTokens[tok] {
			hasExplicitNonProd = true
			break
		}
	}
	if strings.Contains(lowerID, "non-prod") || strings.Contains(lowerID, "pre-prod") {
		hasExplicitNonProd = true
	}

	if !hasExplicitNonProd {
		prodTokens := map[string]bool{
			"prod": true, "prd": true, "production": true, "live": true,
			"pci": true, "hipaa": true, "sox": true, "regulated": true,
		}
		for _, tok := range tokens {
			if prodTokens[tok] {
				signals = append(signals, "project-id:"+tok)
				break
			}
		}
		// Handle suffix/prefix patterns like "prod01" or "prd1"
		if len(signals) == 0 {
			for _, tok := range tokens {
				if (strings.HasPrefix(tok, "prod") || strings.HasPrefix(tok, "prd")) && len(tok) <= 8 {
					signals = append(signals, "project-id:"+tok)
					break
				}
			}
		}
	}

	// Optional custom prod patterns via LAZYGCP_PROD_PATTERNS="core-bank,payments"
	if custom := strings.TrimSpace(os.Getenv("LAZYGCP_PROD_PATTERNS")); custom != "" {
		for _, pat := range strings.Split(custom, ",") {
			p := strings.ToLower(strings.TrimSpace(pat))
			if p != "" && strings.Contains(lowerID, p) {
				signals = append(signals, "env-pattern:"+p)
			}
		}
	}

	if isEnvTruthy("LAZYGCP_PROD_LOCK") {
		signals = append(signals, "env:LAZYGCP_PROD_LOCK=1")
	}

	return len(signals) > 0, signals
}

func (g *WriteGateState) applyProjectPolicyLocked(projectID string, labels map[string]string) {
	g.ProjectID = projectID
	g.BreakGlassUntil = time.Time{}
	g.BreakGlassReason = ""
	g.IsProd, g.ProdSignals = DetectProdProject(projectID, labels)

	switch {
	case g.StrictReadOnly:
		g.Locked = true
		g.LockReason = "Strict Read-Only mode (--read-only): all GCP write/shell actions are permanently blocked"
		g.appendEventLocked("AUTO_LOCKED", OpReadOnly, projectID, "", g.LockReason)
	case g.IsProd && g.AutoProdLock:
		g.Locked = true
		g.LockReason = fmt.Sprintf("Universal Prod Unwritable Gate auto-engaged (%s)", strings.Join(g.ProdSignals, ", "))
		g.appendEventLocked("AUTO_LOCKED", OpReadOnly, projectID, "", g.LockReason)
	default:
		g.Locked = false
		g.LockReason = ""
	}
}

// ReevaluateForProject resets any temporary break-glass unlock and applies prod detection to the new project.
func (g *WriteGateState) ReevaluateForProject(projectID string, labels map[string]string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.applyProjectPolicyLocked(projectID, labels)
}

func (g *WriteGateState) appendEventLocked(evType string, op WriteOpClass, resource, cmd, reason string) {
	g.Events = append([]GateAuditEvent{{
		Timestamp: g.now(),
		EventType: evType,
		ProjectID: g.ProjectID,
		OpClass:   op,
		Resource:  resource,
		Command:   cmd,
		Reason:    reason,
		Actor:     g.Actor,
	}}, g.Events...)
	if len(g.Events) > 100 {
		g.Events = g.Events[:100]
	}
}

// checkExpiryLocked re-engages the prod lock if the break-glass TTL has expired.
func (g *WriteGateState) checkExpiryLocked() {
	if g.StrictReadOnly {
		g.Locked = true
		return
	}
	if !g.Locked && !g.BreakGlassUntil.IsZero() && !g.now().Before(g.BreakGlassUntil) {
		g.Locked = true
		g.BreakGlassUntil = time.Time{}
		g.BreakGlassReason = ""
		g.LockReason = "Break-glass TTL expired — Universal Prod Unwritable Gate automatically re-locked"
		g.appendEventLocked("AUTO_LOCKED", OpReadOnly, g.ProjectID, "", g.LockReason)
	}
}

// IsLocked returns whether writes are currently blocked, along with any active break-glass remaining time.
func (g *WriteGateState) StatusSnapshot() (locked bool, strictRO bool, isProd bool, lockReason string, breakGlassRemaining time.Duration, blockedCount int) {
	if g == nil {
		return false, false, false, "", 0, 0
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.checkExpiryLocked()
	var rem time.Duration
	if !g.Locked && !g.BreakGlassUntil.IsZero() {
		rem = g.BreakGlassUntil.Sub(g.now())
		if rem < 0 {
			rem = 0
		}
	}
	return g.Locked, g.StrictReadOnly, g.IsProd, g.LockReason, rem, g.BlockedCount
}

// AuditEvents returns a copy of recent gate audit events.
func (g *WriteGateState) AuditEvents() []GateAuditEvent {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]GateAuditEvent, len(g.Events))
	copy(out, g.Events)
	return out
}

// ProdSignalsSnapshot returns a thread-safe copy of the signals that classified the project as production.
func (g *WriteGateState) ProdSignalsSnapshot() []string {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, len(g.ProdSignals))
	copy(out, g.ProdSignals)
	return out
}

// Lock immediately engages the Universal Prod Unwritable Gate on the active project.
func (g *WriteGateState) Lock(reason string) {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if reason == "" {
		reason = "Manually locked by operator ([L] Prod Unwritable Gate)"
	}
	g.Locked = true
	g.BreakGlassUntil = time.Time{}
	g.BreakGlassReason = ""
	g.LockReason = reason
	g.appendEventLocked("LOCKED", OpReadOnly, g.ProjectID, "", reason)
}

// UnlockBreakGlass opens a time-boxed break-glass window if the operator types the exact Project ID.
// StrictReadOnly (--read-only) mode can NEVER be unlocked.
func (g *WriteGateState) UnlockBreakGlass(typedProjectID, reason string) error {
	if g == nil {
		return fmt.Errorf("write gate not initialized")
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.StrictReadOnly {
		return fmt.Errorf("cannot unlock: lazygcp was launched with --read-only (immutable read-only mode)")
	}
	if strings.TrimSpace(typedProjectID) != g.ProjectID {
		return fmt.Errorf("confirmation mismatch: type exact project ID %q to authorize break-glass unlock", g.ProjectID)
	}
	r := strings.TrimSpace(reason)
	if r == "" {
		r = "Operator break-glass emergency override"
	}
	g.Locked = false
	g.BreakGlassUntil = g.now().Add(g.BreakGlassTTL)
	g.BreakGlassReason = r
	g.appendEventLocked("UNLOCKED", OpReadOnly, g.ProjectID, "", fmt.Sprintf("Break-glass unlocked for %s (%s)", g.BreakGlassTTL.Round(time.Second), r))
	return nil
}

// ClassifyCommand inspects a raw CLI command across all GCP tools to determine whether it can mutate state.
func ClassifyCommand(cmdStr string) (WriteOpClass, bool) {
	lower := strings.ToLower(strings.TrimSpace(cmdStr))
	if lower == "" {
		return OpReadOnly, false
	}

	// Interactive SSH, tunnels, proxies, or embedded shells can always mutate live workloads/data.
	if strings.Contains(lower, "compute ssh") || strings.Contains(lower, "exec ${shell") || strings.Contains(lower, "gcloud sql connect") || strings.Contains(lower, "kubectl exec") {
		return OpInteractiveShell, true
	}
	if strings.Contains(lower, "start-iap-tunnel") || strings.Contains(lower, "cloud-sql-proxy") || strings.Contains(lower, "run services proxy") {
		return OpProxyTunnel, true
	}

	// Secret payload access is gated separately as sensitive production data access.
	if strings.Contains(lower, "secrets versions access") {
		return OpMutateSecrets, true
	}

	// Explicit read-only gcloud/kubectl inspection verbs (only if command has no mutating verb chained).
	mutatingTokens := []string{
		" delete ", " update ", " update-", " create ", " insert ", " patch ", " replace",
		" remove-iam-policy-binding", " add-iam-policy-binding", " set-iam-policy",
		" services enable ", " services disable ", " instances stop ", " instances start ",
		" instances resume ", " instances reset ", " deploy ", " apply ", " destroy",
		" --disabled", " --no-disabled", " --public-access-prevention", " --source-ranges=",
		" --to-revisions=", " --dead-letter-topic=", " storage rm ", " storage cp ", " storage mv ",
		" kubectl delete", " kubectl apply", " kubectl patch", " kubectl edit", " kubectl scale", " kubectl rollout",
	}
	padded := " " + lower + " "
	isMutating := false
	for _, tok := range mutatingTokens {
		if strings.Contains(padded, tok) {
			isMutating = true
			break
		}
	}
	if !isMutating {
		return OpReadOnly, false
	}

	switch {
	case strings.Contains(lower, "iam") || strings.Contains(lower, "policy-binding") || strings.Contains(lower, "service-accounts"):
		return OpMutateIAM, true
	case strings.Contains(lower, "firewall") || strings.Contains(lower, "access-context-manager") || strings.Contains(lower, "perimeter") || strings.Contains(lower, "networks"):
		return OpMutateNetworkVPCSC, true
	case strings.Contains(lower, "gcloud run") || strings.Contains(lower, "functions") || strings.Contains(lower, "pubsub"):
		return OpMutateCloudRun, true
	case strings.Contains(lower, "disks delete") || strings.Contains(lower, "addresses delete"):
		return OpMutateFinOps, true
	case strings.Contains(lower, "compute instances") || strings.Contains(lower, "container clusters") || strings.Contains(lower, "kubectl"):
		return OpMutateComputeGKE, true
	case strings.Contains(lower, "gcloud sql") || strings.Contains(lower, "gcloud storage") || strings.Contains(lower, "gsutil"):
		return OpMutateStorageSQL, true
	case strings.Contains(lower, "secrets") || strings.Contains(lower, "kms"):
		return OpMutateSecrets, true
	case strings.Contains(lower, "ai ") || strings.Contains(lower, "model-armor") || strings.Contains(lower, "services enable") || strings.Contains(lower, "services disable"):
		return OpMutateVertexAI, true
	default:
		return OpMutateAuditRevert, true
	}
}

// OpClassForCategory maps a ResourceCategory mutation to its explicit WriteOpClass.
func OpClassForCategory(cat ResourceCategory) WriteOpClass {
	switch cat {
	case CatCloudRun:
		return OpMutateCloudRun
	case CatIAMZero:
		return OpMutateIAM
	case CatGKECompute:
		return OpMutateComputeGKE
	case CatStorageSQL:
		return OpMutateStorageSQL
	case CatSecretsEnv:
		return OpMutateSecrets
	case CatNetworkVPC:
		return OpMutateNetworkVPCSC
	case CatVertexAI:
		return OpMutateVertexAI
	case CatFinOps:
		return OpMutateFinOps
	case CatTimeMachine:
		return OpMutateAuditRevert
	default:
		return OpMutateAuditRevert
	}
}

// Evaluate checks whether the given WriteAction is allowed under the Universal Prod Unwritable Gate.
func (g *WriteGateState) Evaluate(action WriteAction) GateDecision {
	opClass := action.OpClass
	if opClass == "" {
		inferred, mut := ClassifyCommand(action.Command)
		if mut {
			opClass = inferred
		} else {
			opClass = OpReadOnly
		}
	}

	// Also run defense-in-depth classification on the raw command string if caller marked it read-only.
	if opClass == OpReadOnly && action.Command != "" {
		if inferred, mut := ClassifyCommand(action.Command); mut {
			opClass = inferred
		}
	}

	if opClass == OpReadOnly {
		return GateDecision{
			Allowed:      true,
			OpClass:      OpReadOnly,
			Reason:       "Read-only inspection permitted",
			CoveredScope: CoveredWriteScopes,
		}
	}

	if g == nil {
		return GateDecision{
			Allowed:      true,
			OpClass:      opClass,
			Reason:       "Write gate inactive",
			CoveredScope: CoveredWriteScopes,
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.checkExpiryLocked()

	if g.Locked {
		g.BlockedCount++
		reason := fmt.Sprintf("BLOCKED by Universal Prod Unwritable Gate [%s]: %s", opClass, g.LockReason)
		g.appendEventLocked("BLOCKED", opClass, action.ResourceName, action.Command, action.Description)
		return GateDecision{
			Allowed:      false,
			OpClass:      opClass,
			Reason:       reason,
			LockedBy:     g.LockReason,
			CanUnlock:    !g.StrictReadOnly,
			CoveredScope: CoveredWriteScopes,
		}
	}

	if !g.BreakGlassUntil.IsZero() {
		g.appendEventLocked("ALLOWED_BREAK_GLASS", opClass, action.ResourceName, action.Command, g.BreakGlassReason)
	}
	return GateDecision{
		Allowed:      true,
		OpClass:      opClass,
		Reason:       "Write permitted by gate",
		CanUnlock:    !g.StrictReadOnly,
		CoveredScope: CoveredWriteScopes,
	}
}

// ExecuteGuardedShellCommand enforces the Universal Prod Unwritable Gate before running any live CLI command.
func ExecuteGuardedShellCommand(gate *WriteGateState, action WriteAction) ([]string, error) {
	dec := gate.Evaluate(action)
	if !dec.Allowed {
		return []string{dec.Reason}, fmt.Errorf("%s", dec.Reason)
	}
	return ExecuteLiveShellCommandMultiLine(action.Command)
}

// StartGuardedBackgroundTunnel enforces the Universal Prod Unwritable Gate before opening a proxy/tunnel.
func StartGuardedBackgroundTunnel(gate *WriteGateState, action WriteAction) (int, error) {
	if action.OpClass == "" {
		action.OpClass = OpProxyTunnel
	}
	dec := gate.Evaluate(action)
	if !dec.Allowed {
		return 0, fmt.Errorf("%s", dec.Reason)
	}
	return StartBackgroundTunnelProcess(action.Command)
}
