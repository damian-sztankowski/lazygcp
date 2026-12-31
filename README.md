<div align="center">
  <h1>⚡ lazygcp</h1>
  <p><strong>The Blazing-Fast Terminal UI (TUI), Inline SSH Cockpit, Live Security/IAM Auditor & Cloud Billing FinOps Engine for Google Cloud</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Google%20Cloud-%234285F4.svg?style=for-the-badge&logo=google-cloud&logoColor=white" alt="Google Cloud" />
    <img src="https://img.shields.io/badge/Go-1.22+-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.22+" />
    <img src="https://img.shields.io/badge/Inline%20PTY-SSH%20%26%20IAP%20Tunnel-38BDF8?style=for-the-badge" alt="Inline PTY SSH & IAP Tunnel" />
    <img src="https://img.shields.io/badge/Live%20IAM-Security%20Audit-10B981?style=for-the-badge" alt="Live IAM Security Audit" />
    <img src="https://img.shields.io/badge/Cross--Correlation-TF%20%E2%86%94%20VPC--SC%20%E2%86%94%20IAM%20%E2%86%94%20Cost-A855F7?style=for-the-badge" alt="Cross-Correlation TF VPC-SC IAM Cost" />
    <img src="https://img.shields.io/badge/Universal%20Gate-Prod%20Unwritable%20(All%20Services)-EF4444?style=for-the-badge" alt="Universal Prod Unwritable Gate" />
    <img src="https://img.shields.io/badge/Dependencies-Zero-F59E0B?style=for-the-badge" alt="Zero Dependencies" />
    <a href="./LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg?style=for-the-badge" alt="Apache 2.0 License" /></a>
  </p>
  <p>
    <img src="./assets/lazygcp-demo.svg" alt="lazygcp Animated Terminal Cockpit Demo" width="100%" />
  </p>
</div>

---

> **Stop waiting 15 seconds for the Google Cloud Console to load browser tabs or memorizing 60-character `gcloud` flags.**  
> `lazygcp` is the zero-config cockpit for **Google Cloud Platform**—initializing with a live animated telemetry radar and connecting directly to your `gcloud` project to give you **10 real-time operational modules** (including a **Unified Cross-Service Correlation Engine linking Terraform ↔ VPC-SC ↔ IAM ↔ Cost**), a **Universal "Prod Unwritable" Gate protecting ALL GCP services beyond Cloud SQL**, an **embedded POSIX PTY & VT100 SSH terminal (Direct SSH & Zero-Trust IAP Tunnel with 1-key IAP Best-Practices auto-setup)**, **live Project IAM & VPC-SC posture assessment**, **Cloud Billing API v1 burn-rate & waste analytics**, **1-key firewall quarantine**, and **1:1 state-accurate Reverse-Terraform HCL export**.

---

## 🌟 Why Engineers Switch to `lazygcp`

| Everyday GCP Pain | Traditional Console / `gcloud` CLI | ⚡ With `lazygcp` |
| :--- | :--- | :--- |
| **Single-Service Silos & Hidden Toxic Chains** | Jump across 5 consoles + Terraform + IAM + VPC-SC + Billing spreadsheets manually | **Module `[0 :corr]` & `[c]` Tab**: Unified **Terraform ↔ VPC-SC ↔ IAM ↔ Cost** correlation matrix detecting live IaC drift (`--tf-dir`), VPC-SC dry-run/unprotected exfiltration gaps, shared-SA lateral movement & correlated spend — plus 1-key unified 4-axis `.tf` patch export (`[w]`) |
| **Accidental Production Writes Across Services** | Read-only replicas only protect Cloud SQL; nothing stops accidental VM SSH, IAM revoke, FW edit, disk delete, or Cloud Run rollback | **Universal "Prod Unwritable" Gate (`[G]` / `[L]` / `[U]` / `--read-only`)**: Auto-engages across **ALL 9+ GCP service domains** (Cloud Run, IAM, GKE/VMs, SQL/GCS, Secrets, VPC/FW/VPC-SC, Vertex AI, FinOps, Audit Rollback & PTY Shells) with time-boxed Break-Glass unlock requiring exact Project ID |
| **SSH into Compute VMs** | Copy zone/project flags, open separate terminal windows, check if VM is stopped | **Module `[3 :gke]`**: Live VM power status (`POWERED ON` / `POWERED OFF`) + **embedded POSIX PTY & VT100 SSH terminal (`[s]`)** right inside the TUI (`Ctrl+F` full-height, blocked automatically when VM is off) |
| **Inspecting Cloud Run & Functions** | Click through 5 console tabs to find env vars, YAML, or revisions | **Module `[1 :run]`**: Live revision traffic splits, **Service YAML export (`[y]`)**, secret unmasking (`[x]`), interactive container shell (`[s]`), and **1-key rollback (`[r]`)** |
| **Over-Privileged Live IAM (`roles/editor`)** | Parse massive JSON outputs from `gcloud projects get-iam-policy` | **Module `[2 :iam]`**: Audits live project IAM policies & Service Accounts (`roles/owner`, `roles/editor`, `allUsers`, Default Compute SAs), shows blast-radius capabilities & exports 1:1 least-privilege Terraform |
| **Querying Cloud SQL & GCS Buckets** | Switch between `gsutil`, `gcloud storage`, and SQL clients | **Module `[4 :sql]`**: **Interactive SQL query prompt (`[e]`)**, live GCS bucket object listing (`ls -lh`), and 1-key Cloud SQL Auth Proxy (`[p]`) |
| **Blocking Active Network Attacks** | Navigate VPC Firewall menus while traffic hits `0.0.0.0/0` | **Module `[6 :net]`**: **1-Key Emergency Firewall Block (`[b]`)** immediately quarantines exposed `0.0.0.0/0` ingress rules to `DENY` (priority 100) |
| **Surprise Cloud Bills & Idle Spend** | Wait for next month's billing invoice | **Module `[8 :cost]`**: Queries **Cloud Billing API v1** for linked Billing Account, Daily/Monthly/Annual Burn Rate, **Service Family Spend Breakdown**, and 1-key waste cleanup |
| **"What Changed 20 Mins Ago?!"** | Write complex `cloudaudit.googleapis.com` queries | **Module `[9 :diff]`**: Streams live Cloud Audit Logs as **`git diff` blocks**, inspects full JSON audit payloads (`[e]`), and generates rollback commands (`[r]`) |
| **ClickOps -> Terraform** | Manually write `.tf` blocks for existing resources | **1:1 Reverse-Terraform (`[t]` / `[w]`)**: Generates exact 1:1 Terraform HCL mapped from live GCP API JSON (boot disks, NICs, subnets, labels, plus `terraform import`) |

---

## 🏗️ System Architecture

```mermaid
flowchart LR
    subgraph Inputs["🔌 Live Google Cloud & IaC Context"]
        ADC["gcloud Config & OAuth2 ADC\n(Active Project / Labels / Org)"]
        REST["Parallel HTTP/2 GCP REST APIs\n(Run • IAM • GKE/VM • SQL/GCS • VPC-SC • Billing)"]
        LOCALTF["Local Terraform Workspace (--tf-dir)\n(terraform.tfstate + *.tf HCL Scanner)"]
    end

    subgraph Engine["⚡ lazygcp Core (Pure Go, 0 Dependencies)"]
        BOOT["Animated Boot Engine\n(Parallel Discovery & Radar)"]
        CORR["Cross-Correlation Engine\n(Terraform ↔ VPC-SC ↔ IAM ↔ Cost)"]
        GATE["Universal Prod Unwritable Gate\n(All GCP Services + Break-Glass TTL)"]
        PTY["Embedded POSIX PTY + VT100\n(Stateful In-TUI SSH & Shell)"]
        TFGEN["1:1 & Unified 4-Axis Terraform\n(Resource + VPC-SC + IAM + FinOps)"]
    end

    subgraph Cockpit["🖥️ 10-Module Interactive TUI + Context Inspector"]
        MODS["Modules [0-9]\nCross-Corr • Run • IAM • GKE/VM • SQL/GCS • Sec • VPC/VPC-SC • AI • FinOps • Diff"]
        XRAY["Context-Aware Inspector Tabs\nOverview • [c] TF↔VPC-SC↔IAM↔Cost • SSH / YAML / IAM • 1:1 Terraform • Logs"]
    end

    ADC --> BOOT
    REST --> BOOT
    LOCALTF --> CORR
    BOOT --> CORR
    BOOT --> GATE
    BOOT --> PTY
    BOOT --> TFGEN
    CORR --> Cockpit
    GATE --> Cockpit
    PTY --> Cockpit
    TFGEN --> Cockpit
```

---

## 🚀 Installation & Quickstart

`lazygcp` is engineered in **100% pure Go with zero external dependencies**—it compiles into a single native binary in under 1 second on macOS (`arm64` / `amd64`), Linux (`arm64` / `amd64`), and Windows (`amd64`).

### Option A: 1-Line Install (macOS & Linux — Recommended)
Downloads the latest prebuilt binary (or compiles natively with Go) and places `lazygcp` directly into `/usr/local/bin` so you can run `lazygcp` immediately from any terminal:

```bash
curl -sSL https://raw.githubusercontent.com/damian-sztankowski/lazygcp/main/install.sh | sh
```

### Option B: Install via `go install`
```bash
go install github.com/damian-sztankowski/lazygcp@latest
```

> **macOS / `zsh` Tip:** `go install` places binaries in `$(go env GOPATH)/bin` (`~/go/bin`), which is not in macOS's default `$PATH`. If `zsh` says `command not found: lazygcp`, run this once to add `~/go/bin` to your `$PATH` (or symlink it into `/usr/local/bin`):
> ```bash
> echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.zshrc && source ~/.zshrc
> # Or symlink into /usr/local/bin:
> sudo ln -sf "$(go env GOPATH)/bin/lazygcp" /usr/local/bin/lazygcp
> ```

### Option C: Build & Install from Source
```bash
git clone https://github.com/damian-sztankowski/lazygcp.git
cd lazygcp
make install
```

### Option D: Windows (Windows Terminal & PowerShell Console)
`lazygcp` includes native Windows Console API support (`kernel32.dll`, zero external dependencies) that automatically enables **256-color ANSI Virtual Terminal Processing**, **UTF-8 (`CP 65001`)**, **single-keystroke raw mode + arrow keys**, and **automatic terminal sizing**:

```powershell
git clone https://github.com/damian-sztankowski/lazygcp.git
cd lazygcp
go build -o lazygcp.exe .

# Run in Windows Terminal (wt.exe) or standard PowerShell (powershell.exe) — NOT PowerShell ISE:
.\lazygcp.exe --demo -p acme-fintech-prod-01
```

> **Windows Note:** Legacy **Windows PowerShell ISE** does not support ANSI/VT100 escape sequences; always run `lazygcp.exe` in **Windows Terminal (`wt`)** or regular **`powershell.exe` / `cmd.exe`**. (For inline POSIX PTY SSH sessions on Windows, run inside WSL.)

### 1. Launch Live Interactive Cockpit (Default)
Running `lazygcp` launches the animated initialization radar while concurrently discovering your active `gcloud` project, resources, live IAM policy bindings, and Cloud Billing status:

```bash
lazygcp
```

### 2. Target a Specific GCP Project or Switch Live Inside the TUI
Pass `-p` on startup, or press **`P` (`Shift+p`)** at any time inside `lazygcp` to open the **Interactive Project Switcher Modal** (`gcloud projects list` with live search):

```bash
# Connect to a specific project ID (auto-locks Prod Unwritable Gate on prod projects)
lazygcp -p my-production-gcp-project

# Enforce strict immutable Read-Only mode across ALL GCP services (break-glass disabled)
lazygcp --read-only -p my-production-gcp-project

# Cross-correlate live GCP resources against local terraform.tfstate / *.tf files
lazygcp corr -p my-production-gcp-project --tf-dir ./infra

# Boot directly into a specific module (corr, run, iam, gke, sql, sec, net, ai, cost, rewind)
lazygcp iam -p my-production-gcp-project
lazygcp gke -p my-production-gcp-project
lazygcp cost
```

### 3. Offline Demo Mode (`--demo`)
Presenting on stage at a conference or testing without internet access? Launch the rich simulated fintech production environment (pass `-p acme-fintech-prod-01` to engage the Prod Unwritable Gate immediately regardless of your local `gcloud` project):

```bash
lazygcp --demo -p acme-fintech-prod-01
```

### 4. CLI Flags & Environment Variables

| Flag / Env Var | Description |
| :--- | :--- |
| `-p, --project <ID>` | Override the active `gcloud` project |
| `--tf-dir <PATH>` | Local directory scanned for `terraform.tfstate` & `*.tf` files for live drift correlation (default: `.`) |
| `--read-only`, `--ro` / `LAZYGCP_READ_ONLY=1` | Enforce immutable Read-Only / Unwritable mode across **all GCP services** (break-glass disabled) |
| `--allow-prod-writes` | Disable automatic prod lock on startup (still prompts `[y/N]` confirmation unless `--read-only` is set) |
| `--break-glass-ttl <DUR>` / `LAZYGCP_BREAK_GLASS_TTL` | Duration of temporary break-glass emergency write window (default: `5m`) |
| `LAZYGCP_PROD_LOCK=1` | Force prod-lock policy on every project regardless of naming |
| `LAZYGCP_PROD_PATTERNS` | Comma-separated custom project ID patterns treated as production (e.g. `core-bank,payments`) |
| `--demo` | Launch offline simulated fintech production environment |
| `--snapshot [MODULE]` | Render a single non-interactive ANSI frame to stdout and exit |

---

## 🧭 The 10 GCP Cockpit Modules (`0`–`9` or `:command`)

| Key | `:cmd` | Module | What It Audits & Controls Live |
| :---: | :---: | :--- | :--- |
| **`0`** | `:corr` | **⬡ Cross-Correlation** | **Unified Terraform ↔ VPC-SC ↔ IAM ↔ Cost Matrix** eliminating single-service silos: local `.tf`/state drift detection (`--tf-dir`), VPC-SC enforcement/dry-run gap mapping, shared-SA lateral-movement chains, correlated spend & unified 4-axis remediation HCL (`[w]`). |
| **`1`** | `:run` | **🚀 Cloud Run & Functions** | Live services & functions, revision traffic splits, `minScale`/`maxScale`, **Knative Service YAML (`[y]`)**, plaintext secret unmasking (`[x]`), interactive container proxy/exec (`[s]`), and 1-key rollback (`[r]`). |
| **`2`** | `:iam` | **◆ IAM Policies & Roles** | Live project IAM & Security posture assessment (`getIamPolicy` + `serviceAccounts`), plain-English breakdown of WHO has access (`roles/owner`, `roles/editor`, `allUsers`, Default Compute SAs), dangerous permission exposure (`[z]`), and 1-key remediation (`[f]`). |
| **`3`** | `:gke` | **⎈ GKE & Compute VMs** | Explicit VM power states (`POWERED ON (RUNNING)`, `POWERED OFF (STOPPED)`), **embedded POSIX PTY & VT100 SSH terminal (`[s]` / `[S]`)** with **Direct SSH vs. IAP Tunnel selector** & **1-key IAP Best-Practices auto-configuration**, and GKE cluster telemetry. |
| **`4`** | `:sql` | **▤ Cloud SQL & Storage** | **Interactive SQL query execution (`[e]`)** on Cloud SQL instances, **live GCS bucket file browser (`[e]`)** (`gcloud storage ls -l`), public access prevention checks, and 1-key Cloud SQL Auth Proxy (`[p]`). |
| **`5`** | `:sec` | **🔑 Secrets & KMS Vault** | Secret Manager inventory, rotation policies, version state, and gated audited secret payload unmasking (`[x]`). |
| **`6`** | `:net` | **🌐 VPC, FW & VPC-SC** | Detailed ingress/egress firewall analysis (`Allowed Ports`, `Source CIDRs`, `Target Tags`), **live VPC Service Controls Perimeters (`accesscontextmanager.googleapis.com/v1`)**, **1-Key Emergency Block (`[b]`)** to quarantine `0.0.0.0/0` rules, and live Firewall Hit Logs. |
| **`7`** | `:ai` | **🤖 Vertex AI & GenAI** | Enabled Vertex AI, Gemini (`generativelanguage`), and Discovery Engine APIs, token burn guardrails, VPC-SC check, and Model Armor templates. |
| **`8`** | `:cost` | **💸 FinOps & Cloud Billing** | **Cloud Billing API v1** overview (`💳 Cloud Billing` account name/ID, active status, currency), **Daily / Monthly / Annual Burn Rate**, **Service Family Spend Breakdown bars**, unattached disk / idle `minScale` detection, and 1-key cleanup (`[f]`). |
| **`9`** | `:diff` | **⏪ Audit Time-Machine** | Streams live `cloudaudit.googleapis.com` admin activity as unified **`git diff` blocks**, **inspects full raw Audit Log JSON (`[e]`)**, and generates/runs the **rollback `gcloud` command (`[r]`)**. |

---

## ⬡ Cross-Service Correlation Engine (`Terraform ↔ VPC-SC ↔ IAM ↔ Cost`)

Instead of forcing engineers to hop between fragmented single-service views, `lazygcp` correlates **every resource across all four control planes** inside **Module `[0 :corr]`** and the **`[c] TF↔VPC-SC↔IAM↔Cost`** tab on every resource:

1. **Terraform (IaC & Live Drift):** Automatically scans `--tf-dir` (default `.`) for `terraform.tfstate` and `*.tf` files using zero external dependencies—classifying resources as `MANAGED`, `DRIFTED` (with concrete attribute diffs such as `public_access_prevention`, `source_ranges`, `service_account`, `machine_type`), `DECLARED`, or `UNMANAGED (ClickOps)`.
2. **VPC Service Controls (Data Exfiltration Perimeter):** Queries `cloudresourcemanager.googleapis.com/v1` (project number & org ancestry) and `accesscontextmanager.googleapis.com/v1` (Access Policies & Service Perimeters) to verify whether each resource's underlying API (`storage.googleapis.com`, `sqladmin.googleapis.com`, `secretmanager.googleapis.com`, `run.googleapis.com`, `aiplatform.googleapis.com`, `compute.googleapis.com`, `container.googleapis.com`) is **`ENFORCED`**, **`DRY-RUN` (audit-only)**, or **`UNPROTECTED`**.
3. **IAM Blast Radius & Shared-SA Lateral Movement:** Correlates every workload's attached Service Account against live project IAM bindings (`roles/owner`, `roles/editor`, `allUsers`, static JSON keys) and highlights **peer workloads across other services sharing the exact same identity**.
4. **FinOps Cost Attribution & Toxic Combinations:** Computes resource spend share (`% of monthly bill`), reclaimable waste, and total correlated SA-chain spend—ranking **Multi-Axis Toxic Combinations** (e.g., *Drifted TF + Unprotected/Dry-Run VPC-SC + Primitive IAM + High Burn*) at the top of Module `[0]` with 1-key export (`[w]`) of a unified 4-axis remediation `.tf` patch.

---

## 🔒 Universal "Prod Unwritable" Gate (All GCP Services Beyond Cloud SQL)

Production write safety should never stop at Cloud SQL read replicas. `lazygcp` enforces a **central, defense-in-depth Universal "Prod Unwritable" Gate** across **every mutating, shell, tunnel, and secret-access boundary**:

- **Automatic Production Detection:** Auto-locks immediately when connecting to (or switching via `[P]` into) any production project detected via Project ID tokens (`prod`, `prd`, `production`, `live`, `pci`, `hipaa`, `sox`—excluding `nonprod`/`preprod`/`dev`/`staging`/`sandbox`), GCP project labels (`env=prod`, `tier=prod`, `prod-unwritable=true`, `write-lock=true`), or `LAZYGCP_PROD_PATTERNS`.
- **Universal Service Coverage (Not Only Cloud SQL):** Blocks mutations and interactive write paths across **Cloud Run & Functions** (`[r]`/`[f]`/`[s]`), **IAM** (`[f]`), **GKE & Compute VMs** (`[s]`/`[S]` SSH PTY, IAP auto-setup, `kubectl`, start/stop), **Cloud SQL & GCS** (`[s]`/`[e]`/`[f]`/`[p]`), **Secret Manager** (live decrypt `[x]`), **VPC Firewalls & VPC-SC** (`[b]`/`[f]`), **Vertex AI** (`[f]`), **FinOps Disk Deletions** (`[f]`), and **Audit Time-Machine Rollbacks** (`[r]`), plus command-level classification at execution time (`ExecuteGuardedShellCommand`). Local `.tf` export (`[w]`) and pure reads always remain allowed.
- **Strict Read-Only Mode (`--read-only` / `--ro` or `LAZYGCP_READ_ONLY=1`):** Permanently disables writes and break-glass unlock across every project and service.
- **Time-Boxed Break-Glass Unlock (`[U]` / `:unlock`):** When `--read-only` is not set, operators can explicitly unlock production for a short TTL (default `5m`, configurable via `--break-glass-ttl`) by typing the **exact Project ID** and an incident/ticket reason. The gate **auto-relocks** on TTL expiry, immediately on **`[L]`** (`:lock`), or on any project switch (**`[P]`**), recording every blocked attempt and transition in the **`[G]` Gate Policy & Audit Log**.

---

## 🖥️ Embedded Inline POSIX PTY SSH Terminal & IAP Best-Practices Setup (Module 3)

When selecting a **running Compute Engine VM** (`POWERED ON (RUNNING)`) in **Module 3 (`[3] GKE & Compute VMs`)**:

1. **Choose Direct SSH or Zero-Trust IAP Tunnel (`[s]` / `[S]`):** Pressing **`s`**, **`Enter`**, or **`S`** opens the **VM SSH Connection Mode Selector Modal**, allowing you to choose between:
   * **`[1] Direct SSH`:** Standard SSH connection (`gcloud compute ssh <vm> --zone=<zone> --project=<project>`).
   * **`[2] IAP Tunnel SSH`:** Zero-Trust SSH over HTTPS via Google Identity-Aware Proxy (`gcloud compute ssh <vm> --zone=<zone> --project=<project> --tunnel-through-iap`).
   * **`[3] Configure IAP Best Practices & Connect`:** Automatically configures IAP TCP forwarding for the VM's VPC and connects.
2. **Automatic IAP Detection & Best-Practices Configuration Prompt:** If you select **IAP Tunnel SSH** and `lazygcp` detects that the VM's VPC network does not yet have an IAP TCP forwarding firewall rule (`35.235.240.0/20` $\rightarrow$ `tcp:22`), `lazygcp` prompts you (`[y/N]`) to automatically configure IAP according to **Google Cloud Best Practices**:
   * Enables the **Identity-Aware Proxy API** (`gcloud services enable iap.googleapis.com`).
   * Creates the **least-privilege ingress firewall rule** (`allow-ssh-ingress-from-iap` allowing `tcp:22` only from Google IAP's `35.235.240.0/20` range on the VM's VPC).
   * Grants the **least-privilege IAM role** (`roles/iap.tunnelResourceAccessor`) to your active account, and immediately opens the inline SSH session over IAP.
3. **Full Interactive Shell & Full-Height Toggle:** Persistent working directory (`cd`), shell history (`↑`/`↓`), `Tab` autocompletion, `Ctrl+C`, `Ctrl+L`, `top`, `htop`, and `vim` work seamlessly inside the TUI. Press **`Ctrl+F`** to toggle full-screen height, or **`Esc`** / **`Ctrl+]`** to detach while keeping your SSH session running in the background.
4. **Power-State Safety Guard:** If a VM is `POWERED OFF (STOPPED)` or `SUSPENDED`, `lazygcp` automatically hides the SSH terminal tab and blocks `[s]` / `[e]` with a clear warning banner and the exact `gcloud compute instances start` command.

---

## 🔬 Context-Aware Inspector Tabs (Bottom Pane)

The bottom inspector adapts its tabs to the active module so VM terminal sessions, Cloud Run YAML, live IAM blast-radius analysis, and 4-axis cross-correlations stay cleanly organized (cycle with **`Tab`** or jump with **`c`**, **`v`**, **`y`**, **`z`**, **`g`**, **`t`**, **`a`**):

* **`[v] Overview`:** Live telemetry, power state, Cloud Billing burn-rate breakdown (Module 8), VPC exposure summary (Module 6), and context-specific action guide (with full multi-line text wrapping so long lines never get cut off).
* **`[c] TF↔VPC-SC↔IAM↔Cost`:** Available on **every resource across all modules**—renders the 4-axis ASCII correlation graph, local Terraform state/HCL drift status, VPC-SC perimeter enforcement posture, IAM blast radius & shared-SA lateral peers, cost attribution, and multi-axis toxic combinations.
* **Module-Specific Deep View:**
  * **Module 1 (Cloud Run & Functions):** **`[y] Service YAML`** (full Knative YAML manifest & env vars).
  * **Module 2 (IAM Policies & Roles):** **`[z] Role & Blast-Radius`** (granted vs. minimal workload permissions and dangerous capabilities exposed on the live project).
  * **Module 3 (GKE & Compute VMs):** **`[s] Live SSH Terminal`** (Direct SSH or IAP Tunnel, shown only when VM is `POWERED ON (RUNNING)`).
* **`[t] 1:1 Terraform` / `Unified Terraform`:** State-accurate Terraform HCL reverse-engineered directly from live GCP JSON (or in Module `[0]`, a unified 4-axis remediation patch combining Resource + VPC-SC Perimeter + IAM + FinOps budget labels). Press **`[w]`** to write `.tf` locally (always permitted even when Prod Unwritable Gate is locked).
* **`[a] Cloud Logs`:** Streams live Cloud Logging entries (`gcloud logging read`) and SRE remediation guidance with automatic multi-line wrapping.

---

## ⌨️ Complete Keyboard Reference

Press **`?`** anywhere inside `lazygcp` to open the interactive **3-Page Extended Help Modal**.

| Shortcut | Action |
| :--- | :--- |
| `↑` / `↓` or `j` / `k` | Move selection up / down in the current resource table |
| `←` / `→` or `h` / `l` | Switch to previous / next GCP module (`0`–`9`) |
| `0` / `1` – `9` | Jump directly to **`[0]` Cross-Correlation Matrix** or GCP Modules `1`–`9` |
| `c` | Open **`[c] TF↔VPC-SC↔IAM↔Cost`** 4-Axis Cross-Correlation Inspector on any resource |
| `G` / `L` / `U` | **Universal Prod Unwritable Gate** — `[G]` Policy & Audit Log, `[L]` Lock All Writes, `[U]` Time-Boxed Break-Glass Unlock |
| `Tab` | Cycle bottom Inspector sub-tabs |
| `P` (`Shift+p`) | **Interactive Project Switcher** — search & switch across all accessible GCP projects |
| `s` / `S` | **Inline PTY SSH Terminal / Mode Selector** — choose **Direct SSH**, **IAP Tunnel SSH**, or **Auto-Configure IAP Best Practices** on running VMs |
| `Ctrl+F` / `Esc` | Toggle **Full-Height SSH Terminal** / Unfocus SSH terminal back to table navigation |
| `e` | **Context Action / Exec** — run remote VM command (Mod 3), SQL query or GCS `ls` (Mod 4), FW logs (Mod 6), FinOps cleanup (Mod 8), or Audit JSON inspect (Mod 9) |
| `b` | **Emergency Firewall Block** — immediately quarantine an open `0.0.0.0/0` firewall rule to `DENY` (Module 6) |
| `y` | **Service YAML** — inspect full Cloud Run / Cloud Function YAML manifest (Module 1) |
| `r` | **1-Keystroke Rollback** — shift Cloud Run traffic to previous healthy revision (Mod 1) or execute Audit Log rollback (Mod 9) |
| `p` | **Start Local Proxy Tunnel** — launch background Cloud SQL Auth Proxy or IAP tunnel |
| `t` / `w` | **1:1 Reverse-Terraform** — view or export state-accurate HCL to `<resource>.tf` |
| `x` | **Unmask / Mask Secrets** — toggle visibility of sensitive environment variables and Secret Manager payloads |
| `R` (`Shift+r`) | **Live Refresh** — re-query Google Cloud APIs for the current project |
| `/` | **Live Fuzzy Filter** — filter current table by name, region, kind, or status |
| `:` | **Command Palette** — execute `:corr`, `:lock`, `:unlock`, `:gate`, `:run`, `:iam`, `:gke`, `:sql`, `:sec`, `:net`, `:ai`, `:cost`, `:diff`, `:project`, `:q` |
| `?` / `q` | Open 3-page Extended Help Modal / Quit `lazygcp` |

---

## 🔄 End-to-End CI/CD & Automated Release Pipeline

`lazygcp` ships with a complete GitHub Actions CI/CD pipeline in [`.github/workflows/`](./.github/workflows):

1. **Pull Request Governance & Quality Gate ([`pr-checks.yml`](./.github/workflows/pr-checks.yml)):**
   * **Conventional PR Title & Hygiene Check:** Enforces semantic PR titles (`feat:`, `fix:`, `perf:`, `refactor:`, `docs:`, `test:`, `ci:`, `chore:`) and scans diffs for accidental secret/credential commits.
   * **Lint, `gofmt` & Static Analysis:** Verifies `gofmt -s`, `go vet ./...`, and Go vulnerability checks.
   * **Multi-OS Unit Test & 5-Target Cross-Compile Matrix:** Runs `go test -v -race ./...` across Ubuntu, macOS, and Windows and verifies clean cross-compilation across `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, and `windows/amd64`.
   * **Maintainer Approval Gate (`CODEOWNERS`):** Verifies PR review & approval status (`APPROVED`) before merge to `main`.
2. **Continuous Integration ([`ci.yml`](./.github/workflows/ci.yml)):**
   * Runs full test suites and multi-architecture binary verification on every push to `main`.
3. **Automated Semantic Release & Release Notes ([`release.yml`](./.github/workflows/release.yml)):**
   * Triggered automatically when changes land on `main` (with semantic version calculation from Conventional Commits), on `v*` tags, or manually via `workflow_dispatch` with optional environment approval.
   * Builds and packages native binaries (`darwin_arm64`, `darwin_amd64`, `linux_amd64`, `linux_arm64`, `windows_amd64`), generates `checksums.txt` (SHA-256), and publishes a categorized **GitHub Release with automated Release Notes**.

---

## 🤝 Contributing & Security

- Please read [`CONTRIBUTING.md`](./CONTRIBUTING.md) for architecture guidelines, cross-platform build tags, and Pull Request workflow.
- Please read [`SECURITY.md`](./SECURITY.md) for our zero-telemetry credential model and vulnerability reporting process.
- Open [`docs/index.html`](./docs/index.html) in any browser to explore the interactive **`lazygcp` Product Website**.

---

## 📄 License

Licensed under the **Apache License, Version 2.0** (the "License"). You may obtain a copy of the License at [`LICENSE`](./LICENSE) or [http://www.apache.org/licenses/LICENSE-2.0](http://www.apache.org/licenses/LICENSE-2.0).

Built with ❤️ for the Google Cloud, SRE & DevSecOps community.
