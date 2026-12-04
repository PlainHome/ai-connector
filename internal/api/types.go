// Package api is the shared contract between the Go engine/server and the
// React wizard. The matching TypeScript lives in wizard/src/api/types.ts and is
// kept honest by examples_test.go + examples.check.ts. Every text field is a
// key into Catalog.Texts, never user-facing text.
package api

// StepID names a wizard step.
type StepID string

const (
	StepWelcome    StepID = "welcome"
	StepInstall    StepID = "install"
	StepFind       StepID = "find"
	StepSignin     StepID = "signin"
	StepCheck      StepID = "check"
	StepBackup     StepID = "backup"
	StepAssistants StepID = "assistants"
	StepAccess     StepID = "access"
	StepConnect    StepID = "connect"
	StepBackups    StepID = "backups"
	StepDone       StepID = "done"
)

// StepOrder is the wizard order, as in the contract.
var StepOrder = []StepID{
	StepWelcome, StepInstall, StepFind, StepSignin, StepCheck, StepBackup,
	StepAssistants, StepAccess, StepConnect, StepBackups, StepDone,
}

type StepStatus string

const (
	StatusTodo    StepStatus = "todo"
	StatusActive  StepStatus = "active"
	StatusDone    StepStatus = "done"
	StatusSkipped StepStatus = "skipped"
	StatusBlocked StepStatus = "blocked"
)

type AssistantID string

const (
	AssistantClaudeCode  AssistantID = "claude_code"
	AssistantAntigravity AssistantID = "antigravity"
	AssistantCodex       AssistantID = "codex"
)

// AssistantFound is how an assistant was found on this computer: its desktop
// app, a command-line tool of it, or only its settings folder.
type AssistantFound string

const (
	FoundApp      AssistantFound = "app"
	FoundCLI      AssistantFound = "cli"
	FoundSettings AssistantFound = "settings"
)

// PlanNeed is what the maker's own pages say about the plan a person needs:
// the free one is enough, a paid one is needed, or the pages do not settle it.
type PlanNeed string

const (
	PlanFree    PlanNeed = "free"
	PlanPaid    PlanNeed = "paid"
	PlanUnknown PlanNeed = "unknown"
)

type Severity string

const (
	SeverityBlock Severity = "block"
	SeverityInfo  Severity = "info"
)

type BackupState string

const (
	BackupIdle    BackupState = "idle"
	BackupRunning BackupState = "running"
	BackupDone    BackupState = "done"
	BackupFailed  BackupState = "failed"
)

// EntryState is the state of our MCP entry in an assistant's config.
type EntryState string

const (
	EntryAbsent  EntryState = "absent"
	EntryOurs    EntryState = "ours"
	EntryForeign EntryState = "foreign"
)

// McpEntry is whether Home Assistant's MCP server integration is present.
type McpEntry string

const (
	McpAbsent  McpEntry = "absent"
	McpPresent McpEntry = "present"
)

type McpScope string

const (
	ScopeAssist  McpScope = "assist"
	ScopeBroad   McpScope = "broad"
	ScopeUnknown McpScope = "unknown"
)

type ChangeKind string

const (
	ChangeToken        ChangeKind = "token"
	ChangeMcpEntry     ChangeKind = "mcp_entry"
	ChangeMcpScope     ChangeKind = "mcp_scope"
	ChangeExpose       ChangeKind = "expose"
	ChangeConfigFile   ChangeKind = "config_file"
	ChangeSSHKey       ChangeKind = "ssh_key"
	ChangeSSHApp       ChangeKind = "ssh_app"
	ChangeSSHLogin     ChangeKind = "ssh_login"
	ChangeProfile      ChangeKind = "profile"
	ChangeWorkdir      ChangeKind = "workdir"
	ChangeInstructions ChangeKind = "instructions"
)

// AccessLevel is how much the assistants may do. The empty value means control.
type AccessLevel string

const (
	LevelControl AccessLevel = "control"
	LevelFull    AccessLevel = "full"
)

// --- Catalog and state ---

type Language struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Reviewed bool   `json:"reviewed"`
}

type CatalogStep struct {
	ID    StepID `json:"id"`
	Title string `json:"title"`
}

type Catalog struct {
	Lang      string            `json:"lang"`
	Languages []Language        `json:"languages"`
	Steps     []CatalogStep     `json:"steps"`
	Texts     map[string]string `json:"texts"`
	// Version is the program's own version, shown in the rail's foot.
	Version string `json:"version"`
	// Origin is the address of the page the program comes from; the wizard shows it as a link.
	Origin string `json:"origin"`
	// Shell is "window" when the wizard is shown in the program's own window,
	// "browser" when it is shown in a browser tab.
	Shell string `json:"shell"`
	// LogFile is the full path of the program's log file, for the details a
	// person copies for a helper. Empty when there is no log.
	LogFile string `json:"log_file,omitempty"`
	// Ideas are the sentences on the page "Getting started with your assistant"
	// for the chosen language (catalog/ideas.json).
	Ideas []Idea `json:"ideas"`
	// InstallWays are the ways of installing Home Assistant that the install
	// step offers, with their pages (catalog/installways.json).
	InstallWays []InstallWay `json:"install_ways"`
}

// InstallWay is one way of installing Home Assistant: pi, minipc or vm.
// Systems, when present, limits the way to those systems.
type InstallWay struct {
	ID       string        `json:"id"`
	Advanced bool          `json:"advanced,omitempty"`
	Systems  []string      `json:"systems,omitempty"`
	Pages    []InstallPage `json:"pages"`
}

// InstallPage is one page of a way; its texts are ui.install.<way>.<page>.*.
// Shot is a picture id, Link one of installer_download, secure_boot_guide,
// ha_install_guide. Systems limits the page to those systems; on a system in
// Untried the page says it was not yet tried there and shows no picture.
type InstallPage struct {
	ID      string   `json:"id"`
	Shot    string   `json:"shot,omitempty"`
	Link    string   `json:"link,omitempty"`
	Systems []string `json:"systems,omitempty"`
	Untried []string `json:"untried,omitempty"`
}

// Idea is one sentence a person can give their assistant. Text and Needs are
// text keys; Group is one of know, dashboard, automations, car, local.
type Idea struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Text  string `json:"text"`
	Needs string `json:"needs"`
	// NeedsFull: the assistant can only do it with the Full helper level.
	NeedsFull bool `json:"needs_full"`
}

// ReportResult is the answer of "Save a report for a helper": the file that
// was written and the folder it is in.
type ReportResult struct {
	Path   string `json:"path"`
	Folder string `json:"folder"`
}

// TrailRequest tells the program which page of the wizard the person is on,
// for the log. Page is one of a fixed list (a step id, guide, promise).
type TrailRequest struct {
	Page string `json:"page"`
}

// PromiseView is the page "What this program sends and stores": the two
// lists of catalog/promise.json with the places resolved for this computer.
// Every sentence is a text key built from the ids (ui.promise.dest.<id>.who
// and so on); only addresses, paths and measured facts travel here.
type PromiseView struct {
	// System is the system the program runs on: windows, darwin or linux.
	System string `json:"system"`
	// Destinations are the places the program itself connects to.
	Destinations []PromiseItem `json:"destinations"`
	// Links are groups of pages that open in the browser after a click.
	Links []PromiseItem `json:"links"`
	// HandedOver are the other programs this program starts.
	HandedOver []PromiseItem `json:"handed_over"`
	// Files are everything the program writes, with paths for this computer.
	Files []PromiseFile `json:"files"`
	// Asks are the kinds of things the program asks Home Assistant to do.
	Asks []PromiseAsk `json:"asks"`
	// Kept is what the window or browser keeps for the program's page.
	Kept []PromiseKept `json:"kept"`
	// Outside are the ids of the notes about what the program cannot control.
	Outside []string `json:"outside"`
	// Window is what is known about the system's web view on this system.
	Window PromiseWindow `json:"window"`
	// LogFile is the full path of the program's log file; empty when there is none.
	LogFile string `json:"log_file,omitempty"`
}

// PromiseItem is one destination, group of links or handed-over program.
type PromiseItem struct {
	ID string `json:"id"`
	// Hosts are the addresses (host or host:port); empty when it is "the address you pick".
	Hosts []string `json:"hosts"`
}

// PromiseAsk is one kind of thing the program asks Home Assistant to do.
// Level is control or full (full: only at the Full helper level).
type PromiseAsk struct {
	ID    string `json:"id"`
	Level string `json:"level"`
}

// PromiseKept is something the window or browser keeps for the page. Store is
// cookie, local_storage, session_storage or clipboard; Names are the names it
// is kept under, if any.
type PromiseKept struct {
	ID    string   `json:"id"`
	Store string   `json:"store"`
	Names []string `json:"names"`
}

// PromiseFile is one thing the program writes. Paths are for this computer;
// empty means it is not made on this kind of computer. Secret is one of no,
// maybe, ha_access, run_key, ssh_key, ha_config, ha_backup.
type PromiseFile struct {
	ID     string   `json:"id"`
	Group  string   `json:"group"`
	Secret string   `json:"secret"`
	Paths  []string `json:"paths"`
}

// PromiseWindow is what was measured about the web view on this system.
// Status is measured, not_measured or not_applicable; Backend is webview2,
// webkit or none.
type PromiseWindow struct {
	Backend string              `json:"backend"`
	Maker   string              `json:"maker"`
	Date    string              `json:"date"`
	Status  string              `json:"status"`
	Items   []PromiseWindowItem `json:"items"`
}

// PromiseWindowItem is one thing the web view was seen (or not seen) doing,
// in the page's language.
type PromiseWindowItem struct {
	ID     string `json:"id"`
	Host   string `json:"host,omitempty"`
	What   string `json:"what"`
	Result string `json:"result"`
}

type Facts struct {
	Version          string `json:"version"`
	InstallationType string `json:"installation_type"`
	IsAdmin          bool   `json:"is_admin"`
	UserName         string `json:"user_name"`
	LocationName     string `json:"location_name"`
	HasSupervisor    bool   `json:"has_supervisor"`
}

type State struct {
	Lang             string                `json:"lang"`
	Theme            string                `json:"theme"`
	Current          StepID                `json:"current"`
	Steps            map[StepID]StepStatus `json:"steps"`
	BaseURL          string                `json:"base_url,omitempty"`
	SignedIn         bool                  `json:"signed_in"`
	Facts            *Facts                `json:"facts,omitempty"`
	Links            map[string]string     `json:"links"`
	DiscoveryEnabled bool                  `json:"discovery_enabled"`
	// CanVisit lists the steps a call to goto would open right now (never the
	// current one). The wizard makes only these steps clickable.
	CanVisit []StepID `json:"can_visit"`
}

// InstallState is how far a new Home Assistant has come, as seen from the
// network: it is still setting itself up, it waits for its first user, or it
// is ready to be used.
type InstallState string

const (
	InstallPreparing  InstallState = "preparing"
	InstallOnboarding InstallState = "onboarding"
	InstallReady      InstallState = "ready"
)

// ImagerInfo is what the wizard needs to know about Raspberry Pi Imager on
// this computer. DownloadURL is empty on a system without a download.
type ImagerInfo struct {
	Installed   bool   `json:"installed"`
	Running     bool   `json:"running"`
	DownloadURL string `json:"download_url"`
	PageURL     string `json:"page_url"`
}

// InstallInstance is a Home Assistant found while watching for a new one.
type InstallInstance struct {
	Name    string       `json:"name"`
	URL     string       `json:"url"`
	Version string       `json:"version"`
	State   InstallState `json:"state"`
	// Mark is "new" (the one just installed), "old" (was on the network when the
	// install began) or "" (nothing can be said).
	Mark string `json:"mark"`
}

// InstallView is the install step: the Imager now, and what the last watch
// round found (empty before the first).
type InstallView struct {
	Imager ImagerInfo        `json:"imager"`
	Found  []InstallInstance `json:"found"`
	// Way and Page are where the person was in the install pages ("" and 0
	// before any choice). Links are the web addresses for this system and language.
	Way   string           `json:"way"`
	Page  int              `json:"page"`
	Links InstallLinksView `json:"links"`
	// System is the system the program runs on (windows, darwin or linux), as
	// the runtime reports it: the install pages skip and mark pages by it.
	System string `json:"system"`
}

// InstallLinksView holds the pinned web addresses the install pages open in
// the browser. The program never contacts them.
type InstallLinksView struct {
	InstallerVersion  string `json:"installer_version,omitempty"`
	InstallerDownload string `json:"installer_download"`
	InstallerReleases string `json:"installer_releases"`
	SecureBootGuide   string `json:"secure_boot_guide"`
	HAInstallGuide    string `json:"ha_install_guide"`
}

// InstallPlaceRequest is the place the person is at in the install pages;
// "" and 0 clear it.
type InstallPlaceRequest struct {
	Way  string `json:"way"`
	Page int    `json:"page"`
}

type Instance struct {
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Version string `json:"version,omitempty"`
	// Landing is set when the announcement carried the landingpage mark: a new
	// Home Assistant OS that is still preparing. Only the install step reads
	// it; it is not part of the contract.
	Landing bool `json:"-"`
	// Host is the name the device announced for itself (the target of its
	// service record, for Home Assistant "<uuid>.local"). It is never stored.
	// Declared is a host name Home Assistant itself declares for local use in
	// its announcement (internal or base URL); the engine uses it only after
	// checking that every look-up answer is a home address and one of them is the
	// address the answer came from. ID is Home Assistant's own id (32 hex digits)
	// and Addr the address the answer came from ("ip:port"): the engine
	// de-duplicates by them. None of these is part of the contract.
	Host     string `json:"-"`
	Declared string `json:"-"`
	ID       string `json:"-"`
	Addr     string `json:"-"`
	// FromName is set for a hit found through a standard name (homeassistant.local).
	FromName bool `json:"-"`
}

type Problem struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Text     string   `json:"text"`
	Link     string   `json:"link,omitempty"`
}

type CheckResult struct {
	Facts    Facts     `json:"facts"`
	OK       bool      `json:"ok"`
	Problems []Problem `json:"problems"`
}

type BackupStatus struct {
	State    BackupState `json:"state"`
	Stage    string      `json:"stage,omitempty"`
	BackupID string      `json:"backup_id,omitempty"`
	Name     string      `json:"name,omitempty"`
	Error    string      `json:"error,omitempty"`
	// Size is the finished backup's size in bytes as Home Assistant reports
	// it; Encrypted is whether Home Assistant says it is protected. Both are
	// set only when the backup is done (and only when Home Assistant told).
	Size      int64 `json:"size,omitempty"`
	Encrypted bool  `json:"encrypted,omitempty"`
	// KitProven: the person proved they hold this Home Assistant's backup key.
	KitProven bool `json:"kit_proven,omitempty"`
	// Copy is the optional copy on this computer; set when the backup is done.
	Copy *BackupCopy `json:"copy,omitempty"`
}

// BackupCopy is the state of "save a copy on this computer". State reuses the
// backup states: idle (not made), running (Done of Total bytes), done (Path is
// the file), failed (Error is a text key, Params fill it). Folder is where
// the file will be or was put.
type BackupCopy struct {
	State  BackupState       `json:"state"`
	Folder string            `json:"folder"`
	Done   int64             `json:"done,omitempty"`
	Total  int64             `json:"total,omitempty"`
	Path   string            `json:"path,omitempty"`
	Error  string            `json:"error,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// --- Assistants, exposure, MCP ---

// AssistantPlan is the catalogue's plan fact: Need, the smallest plan that
// works (set when Need is paid), the day the maker's pages were read, and the
// key of a text that says where it comes from.
type AssistantPlan struct {
	Need         PlanNeed `json:"need"`
	SmallestPlan string   `json:"smallest_plan,omitempty"`
	Checked      string   `json:"checked"`
	NoteKey      string   `json:"note_key"`
}

// Assistant is one AI assistant on this computer. Found says how it was found
// (empty when it was not). The rest, from AppName down, is the catalogue's
// data for this system: the app's name, its maker, the text key of the
// one-sentence description, the maker's sign-up and price pages, and the plan
// fact. DownloadURL is the maker's download page for this system.
type Assistant struct {
	ID             AssistantID    `json:"id"`
	Installed      bool           `json:"installed"`
	Found          AssistantFound `json:"found,omitempty"`
	Supported      bool           `json:"supported"`
	ConfigPath     string         `json:"config_path,omitempty"`
	Entry          EntryState     `json:"entry"`
	DownloadURL    string         `json:"download_url"`
	AppName        string         `json:"app_name"`
	Maker          string         `json:"maker"`
	DescriptionKey string         `json:"description_key"`
	SignUpURL      string         `json:"sign_up_url"`
	PriceURL       string         `json:"price_url"`
	Plan           AssistantPlan  `json:"plan"`
}

// ExposeEntity is one thing the person can share. Kind says in a word what an
// assistant could do with it (read, onoff, openclose, unlock, alarm, run, watch,
// list, adjust); Device is its device's name; Diagnostic marks the entries Home
// Assistant files as diagnostic or configuration.
type ExposeEntity struct {
	EntityID    string `json:"entity_id"`
	Name        string `json:"name"`
	Domain      string `json:"domain"`
	Kind        string `json:"kind"`
	Device      string `json:"device,omitempty"`
	Exposed     bool   `json:"exposed"`
	Preselected bool   `json:"preselected"`
	Diagnostic  bool   `json:"diagnostic,omitempty"`
	Risky       bool   `json:"risky,omitempty"`
}

// ExposeGroup is the entries of one kind that belong to no device.
type ExposeGroup struct {
	Domain   string         `json:"domain"`
	Risky    bool           `json:"risky"`
	Entities []ExposeEntity `json:"entities"`
}

// ExposeDevice is a device with its entries; More holds the diagnostic and
// configuration ones.
type ExposeDevice struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Entities []ExposeEntity `json:"entities"`
	More     []ExposeEntity `json:"more"`
}

// ExposeRoom is the devices of one room; the room with an empty id holds the
// devices that have none.
type ExposeRoom struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Devices []ExposeDevice `json:"devices"`
}

// ExposeLocks is the last group: whole devices that have a lock or an alarm
// panel, and the lock and alarm entries without a device. Nothing in it is
// ever pre-ticked.
type ExposeLocks struct {
	Devices []ExposeDevice `json:"devices"`
	Loose   []ExposeEntity `json:"loose"`
}

// ExposeView: Shared is what is already shared; Rooms, Other and Locks hold
// everything else, each entry once.
type ExposeView struct {
	Shared []ExposeEntity `json:"shared"`
	Rooms  []ExposeRoom   `json:"rooms"`
	Other  []ExposeGroup  `json:"other"`
	Locks  ExposeLocks    `json:"locks"`
	// Ungrouped: the devices could not be read, so the list is flat and nothing is pre-ticked.
	Ungrouped bool `json:"ungrouped,omitempty"`
}

// All is every entry of the view once: shared, by room, other, then the locks group.
func (v ExposeView) All() []ExposeEntity {
	var out []ExposeEntity
	out = append(out, v.Shared...)
	dev := func(d ExposeDevice) {
		out = append(out, d.Entities...)
		out = append(out, d.More...)
	}
	for _, r := range v.Rooms {
		for _, d := range r.Devices {
			dev(d)
		}
	}
	for _, g := range v.Other {
		out = append(out, g.Entities...)
	}
	for _, d := range v.Locks.Devices {
		dev(d)
	}
	return append(out, v.Locks.Loose...)
}

type McpView struct {
	Entry McpEntry `json:"entry"`
	Scope McpScope `json:"scope"`
}

// --- Connect ---

// ConnectRequest: PlanID is required for apply (the plan_id of the plan the
// user approved) and ignored by plan.
type ConnectRequest struct {
	Assistants     []AssistantID `json:"assistants"`
	Expose         []string      `json:"expose"`
	ConfirmRisky   []string      `json:"confirm_risky"`
	ReplaceForeign []AssistantID `json:"replace_foreign"`
	Level          AccessLevel   `json:"level"`        // "" means control
	ConfirmFull    bool          `json:"confirm_full"` // the one explicit confirmation Full needs
	// SkipNotes: assistants whose own instructions file the person does not want the
	// note about the working folder in (Full only); each is recorded as skipped.
	SkipNotes []AssistantID `json:"skip_notes,omitempty"`
	PlanID    string        `json:"plan_id,omitempty"`
}

type Change struct {
	Kind   ChangeKind        `json:"kind"`
	Target string            `json:"target"`
	Text   string            `json:"text"`
	Params map[string]string `json:"params"`
}

// AppliedChange is Change plus the outcome (embedded: the JSON is flat).
type AppliedChange struct {
	Change
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	JournalID string `json:"journal_id,omitempty"`
}

type VerifyResult struct {
	OK    bool   `json:"ok"`
	Tools int    `json:"tools"`
	Error string `json:"error,omitempty"`
}

type ConnectResult struct {
	Changes []AppliedChange         `json:"changes"`
	Verify  map[string]VerifyResult `json:"verify"`
}

// --- Backups and journal ---

type BackupAgent struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Selected bool   `json:"selected"`
}

// BackupsView: Existing is true when Home Assistant already has any backup
// setting (flag, location, key or schedule); the engine then changes nothing.
type BackupsView struct {
	Automatic          bool          `json:"automatic"`
	Existing           bool          `json:"existing"`
	Schedule           string        `json:"schedule,omitempty"`
	Agents             []BackupAgent `json:"agents"`
	EmergencyKitNeeded bool          `json:"emergency_kit_needed"`
	// Encrypted: Home Assistant has automatic backups and a key, so its backups
	// cannot be opened without the emergency kit (whoever set the key up).
	Encrypted bool `json:"encrypted,omitempty"`
	// KitProven (and when) or KitWaived (went on without proving it).
	KitProven   bool   `json:"kit_proven,omitempty"`
	KitProvenAt string `json:"kit_proven_at,omitempty"`
	KitWaived   bool   `json:"kit_waived,omitempty"`
	// Locations: where Home Assistant's automatic backups are kept, by its own
	// settings (empty while automatic backups are off). Where is local_only
	// when the only place is Home Assistant itself, outside when at least one
	// place is somewhere else (cloud, a drive, a network share).
	Locations []BackupLocation `json:"locations"`
	Where     string           `json:"where,omitempty"`
}

// BackupLocation is one place copies are kept. Kind is local, cloud,
// onedrive, google_drive, network or other; Name is what Home Assistant calls
// it (the wizard uses it for network and other).
//
// Available says Home Assistant lists the place as usable now (its list of backup
// agents). A place that is ticked in the settings but not available (signed out of
// Home Assistant Cloud, a network share that is down) is not a place copies are kept.
type BackupLocation struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Available bool   `json:"available"`
}

// Where values of BackupsView.
const (
	WhereLocalOnly = "local_only"
	WhereOutside   = "outside"
)

type JournalEntry struct {
	ID     string            `json:"id"`
	Time   string            `json:"time"`
	Kind   string            `json:"kind"`
	Target string            `json:"target"`
	Text   string            `json:"text"`
	Params map[string]string `json:"params"`
	Undone bool              `json:"undone"`
}

// --- Request bodies ---

type LangRequest struct {
	Lang string `json:"lang"`
}

// ThemeRequest sets the colour theme: "system", "light" or "dark".
type ThemeRequest struct {
	Theme string `json:"theme"`
}

// AssistantOpenRequest asks the program to start one assistant's desktop app.
// Only the id travels; the target is fixed in the program.
type AssistantOpenRequest struct {
	ID AssistantID `json:"id"`
}

// AssistantTriedRequest records that the person tried one assistant and it
// worked. Only the id travels.
type AssistantTriedRequest struct {
	ID AssistantID `json:"id"`
}

// OKResponse is the answer of a call that only does something.
type OKResponse struct {
	OK bool `json:"ok"`
}

type GotoRequest struct {
	Step StepID `json:"step"`
}

type ConnectURLRequest struct {
	URL string `json:"url"`
	// Found says where the address came from: true when the person picked a
	// card from the search, false when they typed it. Absent (an older caller)
	// is read the safe way: guarded when the name is known as found.
	Found *bool `json:"found,omitempty"`
}

type BackupsApplyRequest struct {
	Automatic bool     `json:"automatic"`
	Agents    []string `json:"agents"`
}

// KitVerifyRequest carries exactly one proof that the person has the backup
// encryption key: File is the text of the emergency kit file they chose, Last4
// is the last four characters of the key. Neither is stored or logged.
type KitVerifyRequest struct {
	File  string `json:"file,omitempty"`
	Last4 string `json:"last4,omitempty"`
}

// KitWaiveRequest is the deliberate way out: go on without proving the kit.
// Understood must be true; the engine refuses otherwise.
type KitWaiveRequest struct {
	Understood bool `json:"understood"`
}

// KitVerifyResult: whether the proof matches the key Home Assistant uses now.
type KitVerifyResult struct {
	OK bool `json:"ok"`
}

// UndoRequest: an empty IDs list means everything.
type UndoRequest struct {
	IDs []string `json:"ids"`
}

// --- Response wrappers ---

type DiscoverResponse struct {
	Instances []Instance `json:"instances"`
}

type FindConnectResponse struct {
	BaseURL   string `json:"base_url"`
	Onboarded bool   `json:"onboarded"`
}

type SignInBeginResponse struct {
	AuthorizeURL string `json:"authorize_url"`
}

type AssistantsResponse struct {
	Assistants []Assistant `json:"assistants"`
}

// PlanResponse: PlanID identifies exactly these changes (a hash); apply
// refuses with engine.plan_changed if the plan it recomputes has another id.
type PlanResponse struct {
	PlanID  string   `json:"plan_id"`
	Changes []Change `json:"changes"`
}

type JournalResponse struct {
	Entries []JournalEntry `json:"entries"`
}

type UndoResult struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type UndoResponse struct {
	Results []UndoResult `json:"results"`
}

// ErrorResponse is the body of every non-2xx answer. Error is a text key.
type ErrorResponse struct {
	Error  string `json:"error"`
	Detail string `json:"detail,omitempty"`
	// Params fill the placeholders of the text for Error (for example the id
	// of a step to finish first).
	Params map[string]string `json:"params,omitempty"`
}

// ConnectEvent is the payload of the "connect" server-sent event.
type ConnectEvent struct {
	Index  int           `json:"index"`
	Change AppliedChange `json:"change"`
}
