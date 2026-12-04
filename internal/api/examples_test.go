package api

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "regenerate wizard/src/api/examples.json")

const examplesPath = "../../wizard/src/api/examples.json"

type example struct {
	name  string
	value any
}

var (
	// full examples carry every key, the optional ones too
	exampleEntity = ExposeEntity{EntityID: "sensor.fridge_temp", Name: "Fridge temperature", Domain: "sensor", Kind: "read", Device: "Fridge", Exposed: true, Preselected: true, Diagnostic: true, Risky: true}
	exampleDiag   = ExposeEntity{EntityID: "sensor.fridge_signal", Name: "Fridge signal", Domain: "sensor", Kind: "read", Device: "Fridge", Exposed: true, Preselected: true, Diagnostic: true, Risky: true}
)

var (
	examplePage = InstallPage{ID: "admin", Shot: "hai_admin", Link: "installer_download", Systems: []string{"windows", "darwin"}, Untried: []string{"darwin"}}
	exampleWay  = InstallWay{ID: "minipc", Advanced: true, Systems: []string{"windows"}, Pages: []InstallPage{examplePage}}
)

var facts = Facts{
	Version: "2026.2.1", InstallationType: "Home Assistant OS", IsAdmin: true,
	UserName: "Sam", LocationName: "Home", HasSupervisor: true,
}

var change = Change{
	Kind: ChangeExpose, Target: "light.kitchen", Text: "change.expose",
	Params: map[string]string{"entity": "light.kitchen"},
}

// minimal: every optional field absent, every collection empty.
var minChange = Change{Kind: ChangeToken, Target: "ha", Text: "change.token", Params: map[string]string{}}

// allTodo: Record<StepId,StepStatus> has every step, so even a minimal State does.
func allTodo() map[StepID]StepStatus {
	m := map[StepID]StepStatus{}
	for _, id := range StepOrder {
		m[id] = StatusTodo
	}
	return m
}

func examples() []example {
	applied := AppliedChange{Change: change, OK: false, Error: "error.apply", JournalID: "j-1"}
	minApplied := AppliedChange{Change: minChange, OK: true}
	return []example{
		{"Catalog", Catalog{
			Lang:      "en",
			Languages: []Language{{Code: "en", Name: "English", Reviewed: true}, {Code: "da", Name: "Dansk", Reviewed: false}},
			Steps:     []CatalogStep{{ID: StepWelcome, Title: "step.welcome.title"}},
			Texts:     map[string]string{"step.welcome.title": "Welcome"},
			Version:   "0.3.0-dev+4e72ad5", Origin: "https://example.test/project", Shell: "window", LogFile: "/home/anne/.config/plainhome-ai-connector/plainhome-ai-connector.log",
			Ideas:       []Idea{{ID: "know_1", Group: "know", Text: "ui.guide.idea.know_1", Needs: "ui.guide.need.know_1", NeedsFull: true}},
			InstallWays: []InstallWay{exampleWay},
		}},
		{"Catalog_min", Catalog{Lang: "en", Languages: []Language{}, Steps: []CatalogStep{}, Texts: map[string]string{}, Shell: "browser", Ideas: []Idea{}, InstallWays: []InstallWay{}}},
		{"InstallWay", exampleWay},
		{"InstallWay_min", InstallWay{ID: "pi", Pages: []InstallPage{}}},
		{"InstallPage", examplePage},
		{"InstallPage_min", InstallPage{ID: "need"}},
		{"Idea", Idea{ID: "know_1", Group: "know", Text: "ui.guide.idea.know_1", Needs: "ui.guide.need.know_1", NeedsFull: true}},
		{"ReportResult", ReportResult{Path: "/home/anne/Downloads/plainhome-ai-connector-report-2026-11-23-2200.txt", Folder: "/home/anne/Downloads"}},
		{"TrailRequest", TrailRequest{Page: "guide"}},
		{"State", State{
			Lang: "en", Theme: "dark", Current: StepFind,
			Steps: map[StepID]StepStatus{
				StepWelcome: StatusDone, StepInstall: StatusSkipped, StepFind: StatusActive, StepSignin: StatusTodo, StepCheck: StatusBlocked,
				StepBackup: StatusSkipped, StepAssistants: StatusTodo, StepAccess: StatusTodo,
				StepConnect: StatusTodo, StepBackups: StatusTodo, StepDone: StatusTodo,
			},
			BaseURL: "http://homeassistant.local:8123", SignedIn: true, Facts: &facts,
			Links: map[string]string{"settings": "http://homeassistant.local:8123/config"}, DiscoveryEnabled: true,
			CanVisit: []StepID{StepWelcome, StepInstall, StepSignin},
		}},
		{"State_min", State{Lang: "en", Theme: "system", Current: StepWelcome, Steps: allTodo(), Links: map[string]string{}, CanVisit: []StepID{}}},
		{"Instance", Instance{Name: "Home", BaseURL: "http://homeassistant.local:8123", Version: "2026.2.1"}},
		{"Instance_min", Instance{Name: "Home", BaseURL: "http://homeassistant.local:8123"}},
		{"Facts", facts},
		{"ImagerInfo", ImagerInfo{Installed: true, Running: false, DownloadURL: "https://downloads.raspberrypi.com/imager/imager_latest.exe", PageURL: "https://www.raspberrypi.com/software/"}},
		{"ImagerInfo_min", ImagerInfo{PageURL: "https://www.raspberrypi.com/software/"}},
		{"InstallInstance", InstallInstance{Name: "homeassistant", URL: "http://192.168.1.50", Version: "2026.11.2", State: InstallOnboarding}},
		{"InstallView", InstallView{
			Imager: ImagerInfo{Installed: true, Running: true, DownloadURL: "https://downloads.raspberrypi.com/imager/imager_latest.exe", PageURL: "https://www.raspberrypi.com/software/"},
			Found:  []InstallInstance{{Name: "homeassistant", URL: "http://192.168.1.50", Version: "2026.11.2", State: InstallReady}},
			Way:    "minipc", Page: 3, System: "darwin",
			Links: InstallLinksView{InstallerVersion: "1.0.0-beta.2", InstallerDownload: "https://example.org/download", InstallerReleases: "https://example.org/releases", SecureBootGuide: "https://example.org/guide", HAInstallGuide: "https://example.org/install"},
		}},
		{"InstallView_min", InstallView{Imager: ImagerInfo{PageURL: "https://www.raspberrypi.com/software/"}, Found: []InstallInstance{}}},
		{"Problem", Problem{Code: "not_admin", Severity: SeverityBlock, Text: "problem.not_admin", Link: "http://homeassistant.local:8123/profile"}},
		{"Problem_min", Problem{Code: "old", Severity: SeverityInfo, Text: "problem.old"}},
		{"CheckResult", CheckResult{Facts: facts, OK: false, Problems: []Problem{{Code: "not_admin", Severity: SeverityBlock, Text: "problem.not_admin", Link: "http://homeassistant.local:8123/profile"}}}},
		{"CheckResult_min", CheckResult{Facts: facts, OK: true, Problems: []Problem{}}},
		{"BackupStatus", BackupStatus{State: BackupFailed, Stage: "creating", BackupID: "abc123", Name: "plainhome-ai-connector", Error: "error.backup",
			Size: 104857600, Encrypted: true, KitProven: true, Copy: &BackupCopy{State: BackupFailed, Folder: "/home/u/Downloads", Done: 1024, Total: 2048, Path: "/home/u/Downloads/copy.tar", Error: "error.copy", Params: map[string]string{"need": "2 GB"}}}},
		{"BackupStatus_min", BackupStatus{State: BackupIdle}},
		{"AssistantOpenRequest", AssistantOpenRequest{ID: AssistantCodex}},
		{"InstallPlaceRequest", InstallPlaceRequest{Way: "vm", Page: 1}},
		{"InstallLinksView", InstallLinksView{InstallerVersion: "1.0.0-beta.2", InstallerDownload: "https://example.org/download", InstallerReleases: "https://example.org/releases", SecureBootGuide: "https://example.org/guide", HAInstallGuide: "https://example.org/install"}},
		{"AssistantTriedRequest", AssistantTriedRequest{ID: AssistantClaudeCode}},
		{"OKResponse", OKResponse{OK: true}},
		{"AssistantPlan", AssistantPlan{Need: PlanPaid, SmallestPlan: "Pro", Checked: "2026-11-23", NoteKey: "ui.assistant.claude_code.plan_note"}},
		{"AssistantPlan_min", AssistantPlan{Need: PlanUnknown, Checked: "2026-11-23", NoteKey: "ui.assistant.codex.plan_note"}},
		{"Assistant", Assistant{ID: AssistantClaudeCode, Installed: true, Found: FoundApp, Supported: true, ConfigPath: "/home/u/.claude.json", Entry: EntryForeign,
			DownloadURL: "https://claude.com/download", AppName: "Claude", Maker: "Anthropic", DescriptionKey: "ui.assistant.claude_code.desc",
			SignUpURL: "https://claude.ai/login", PriceURL: "https://claude.com/pricing",
			Plan: AssistantPlan{Need: PlanPaid, SmallestPlan: "Pro", Checked: "2026-11-23", NoteKey: "ui.assistant.claude_code.plan_note"}}},
		{"Assistant_min", Assistant{ID: AssistantCodex, Entry: EntryAbsent, DownloadURL: "https://chatgpt.com/download", AppName: "ChatGPT", Maker: "OpenAI",
			DescriptionKey: "ui.assistant.codex.desc", SignUpURL: "https://chatgpt.com/", PriceURL: "https://chatgpt.com/pricing",
			Plan: AssistantPlan{Need: PlanFree, Checked: "2026-11-23", NoteKey: "ui.assistant.codex.plan_note"}}},
		{"ExposeView", ExposeView{
			Shared: []ExposeEntity{exampleEntity},
			Rooms:  []ExposeRoom{{ID: "kitchen", Name: "Kitchen", Devices: []ExposeDevice{{ID: "d1", Name: "Fridge", Entities: []ExposeEntity{exampleEntity}, More: []ExposeEntity{exampleDiag}}}}},
			Other:  []ExposeGroup{{Domain: "scene", Risky: true, Entities: []ExposeEntity{exampleEntity}}},
			Locks: ExposeLocks{Devices: []ExposeDevice{{ID: "d2", Name: "Front door", Entities: []ExposeEntity{exampleEntity}, More: []ExposeEntity{exampleDiag}}},
				Loose: []ExposeEntity{exampleEntity}},
			Ungrouped: true}},
		{"ExposeView_min", ExposeView{Shared: []ExposeEntity{}, Rooms: []ExposeRoom{}, Other: []ExposeGroup{}, Locks: ExposeLocks{Devices: []ExposeDevice{}, Loose: []ExposeEntity{}}}},
		{"McpView", McpView{Entry: McpPresent, Scope: ScopeBroad}},
		{"McpView_min", McpView{Entry: McpAbsent, Scope: ScopeUnknown}},
		{"ConnectRequest", ConnectRequest{
			Assistants: []AssistantID{AssistantClaudeCode, AssistantAntigravity}, Expose: []string{"light.kitchen"},
			ConfirmRisky: []string{"lock.front"}, ReplaceForeign: []AssistantID{AssistantCodex},
			Level: LevelFull, ConfirmFull: true, SkipNotes: []AssistantID{AssistantAntigravity},
			PlanID: "3f2a9c41d07b5e68a1c4f092",
		}},
		{"ConnectRequest_min", ConnectRequest{Assistants: []AssistantID{}, Expose: []string{}, ConfirmRisky: []string{}, ReplaceForeign: []AssistantID{}, Level: LevelControl}},
		{"Change", change},
		{"Change_min", minChange},
		{"AppliedChange", applied},
		{"AppliedChange_min", minApplied},
		{"ConnectResult", ConnectResult{Changes: []AppliedChange{applied}, Verify: map[string]VerifyResult{"claude_code": {OK: false, Tools: 0, Error: "error.verify"}}}},
		{"ConnectResult_min", ConnectResult{Changes: []AppliedChange{}, Verify: map[string]VerifyResult{"codex": {OK: true, Tools: 12}}}},
		{"VerifyResult", VerifyResult{OK: false, Tools: 0, Error: "error.verify"}},
		{"VerifyResult_min", VerifyResult{OK: true, Tools: 12}},
		{"BackupsView", BackupsView{Automatic: true, Existing: true, Schedule: "daily", Agents: []BackupAgent{{ID: "backup.local", Name: "This system", Selected: true}}, EmergencyKitNeeded: true, Encrypted: true, KitProven: true, KitProvenAt: "2026-11-23T10:00:00Z", KitWaived: true,
			Locations: []BackupLocation{{ID: "backup.local", Name: "This system", Kind: "local", Available: true}}, Where: WhereLocalOnly}},
		{"BackupsView_min", BackupsView{Agents: []BackupAgent{}, Locations: []BackupLocation{}}},
		{"JournalEntry", JournalEntry{ID: "j-1", Time: "2026-11-21T10:00:00Z", Kind: "expose", Target: "light.kitchen", Text: "change.expose", Params: map[string]string{"entity": "light.kitchen"}, Undone: true}},
		{"JournalEntry_min", JournalEntry{ID: "j-2", Time: "2026-11-21T10:00:00Z", Kind: "token", Target: "ha", Text: "change.token", Params: map[string]string{}}},
		{"LangRequest", LangRequest{Lang: "da"}},
		{"ThemeRequest", ThemeRequest{Theme: "dark"}},
		{"GotoRequest", GotoRequest{Step: StepAssistants}},
		{"ConnectURLRequest", ConnectURLRequest{URL: "http://homeassistant.local:8123", Found: boolPtr(true)}},
		{"ConnectURLRequest_min", ConnectURLRequest{URL: "http://homeassistant.local:8123"}},
		{"BackupsApplyRequest", BackupsApplyRequest{Automatic: true, Agents: []string{"backup.local"}}},
		{"KitVerifyRequest", KitVerifyRequest{File: "kit text", Last4: "2345"}},
		{"KitVerifyRequest_min", KitVerifyRequest{}},
		{"KitVerifyResult", KitVerifyResult{OK: true}},
		{"KitWaiveRequest", KitWaiveRequest{Understood: true}},
		{"BackupCopy", BackupCopy{State: BackupDone, Folder: "/home/u/Downloads", Done: 2048, Total: 2048, Path: "/home/u/Downloads/copy.tar", Error: "error.copy", Params: map[string]string{"need": "2 GB"}}},
		{"BackupCopy_min", BackupCopy{State: BackupIdle, Folder: "/home/u/Downloads"}},
		{"BackupsApplyRequest_min", BackupsApplyRequest{Agents: []string{}}},
		{"UndoRequest", UndoRequest{IDs: []string{"j-1"}}},
		{"UndoRequest_min", UndoRequest{IDs: []string{}}},
		{"DiscoverResponse", DiscoverResponse{Instances: []Instance{{Name: "Home", BaseURL: "http://homeassistant.local:8123", Version: "2026.2.1"}}}},
		{"DiscoverResponse_min", DiscoverResponse{Instances: []Instance{}}},
		{"FindConnectResponse", FindConnectResponse{BaseURL: "http://homeassistant.local:8123", Onboarded: true}},
		{"SignInBeginResponse", SignInBeginResponse{AuthorizeURL: "http://homeassistant.local:8123/auth/authorize?client_id=x"}},
		{"AssistantsResponse", AssistantsResponse{Assistants: []Assistant{{ID: AssistantAntigravity, Installed: true, Found: FoundCLI, Supported: true, ConfigPath: "/home/u/mcp.json", Entry: EntryOurs, DownloadURL: "https://example.invalid/download",
			AppName: "Antigravity", Maker: "Google", DescriptionKey: "ui.assistant.antigravity.desc", SignUpURL: "https://example.invalid/signup", PriceURL: "https://example.invalid/price",
			Plan: AssistantPlan{Need: PlanPaid, SmallestPlan: "Pro", Checked: "2026-11-23", NoteKey: "ui.assistant.antigravity.plan_note"}}}}},
		{"AssistantsResponse_min", AssistantsResponse{Assistants: []Assistant{}}},
		{"PlanResponse", PlanResponse{PlanID: "3f2a9c41d07b5e68a1c4f092", Changes: []Change{change}}},
		{"PlanResponse_min", PlanResponse{Changes: []Change{}}},
		{"JournalResponse", JournalResponse{Entries: []JournalEntry{{ID: "j-1", Time: "2026-11-21T10:00:00Z", Kind: "expose", Target: "light.kitchen", Text: "change.expose", Params: map[string]string{}, Undone: false}}}},
		{"JournalResponse_min", JournalResponse{Entries: []JournalEntry{}}},
		{"UndoResult", UndoResult{ID: "j-1", OK: false, Error: "error.undo"}},
		{"UndoResult_min", UndoResult{ID: "j-1", OK: true}},
		{"UndoResponse", UndoResponse{Results: []UndoResult{{ID: "j-1", OK: false, Error: "error.undo"}}}},
		{"UndoResponse_min", UndoResponse{Results: []UndoResult{}}},
		{"ErrorResponse", ErrorResponse{Error: "engine.step_not_reachable.step", Detail: "GET /api/state: 500", Params: map[string]string{"step": "backup"}}},
		{"ErrorResponse_min", ErrorResponse{Error: "error.unknown"}},
		{"ConnectEvent", ConnectEvent{Index: 2, Change: applied}},
		{"Language", Language{Code: "da", Name: "Dansk", Reviewed: false}},
		{"CatalogStep", CatalogStep{ID: StepDone, Title: "step.done.title"}},
		{"ExposeEntity", ExposeEntity{EntityID: "light.kitchen", Name: "Kitchen", Domain: "light", Kind: "onoff", Device: "Kitchen lamp", Exposed: true, Preselected: true, Diagnostic: true, Risky: true}},
		{"ExposeEntity_min", ExposeEntity{EntityID: "light.kitchen", Name: "Kitchen", Domain: "light", Kind: "onoff"}},
		{"ExposeDevice", ExposeDevice{ID: "d1", Name: "Fridge", Entities: []ExposeEntity{exampleEntity}, More: []ExposeEntity{exampleDiag}}},
		{"ExposeRoom", ExposeRoom{ID: "kitchen", Name: "Kitchen", Devices: []ExposeDevice{}}},
		{"ExposeLocks", ExposeLocks{Devices: []ExposeDevice{}, Loose: []ExposeEntity{}}},
		{"BackupLocation", BackupLocation{ID: "onedrive.abc", Name: "OneDrive", Kind: "onedrive", Available: true}},
		{"ExposeGroup", ExposeGroup{Domain: "light", Risky: false, Entities: []ExposeEntity{exampleEntity}}},
		{"ExposeGroup_min", ExposeGroup{Domain: "light", Entities: []ExposeEntity{}}},
		{"BackupAgent", BackupAgent{ID: "backup.local", Name: "This system", Selected: true}},
		{"PromiseView", PromiseView{
			System:       "windows",
			Destinations: []PromiseItem{{ID: "home_assistant", Hosts: []string{}}, {ID: "ha_image_list", Hosts: []string{"version.home-assistant.io:443"}}},
			Links:        []PromiseItem{{ID: "raspberry_pi", Hosts: []string{"www.raspberrypi.com"}}},
			HandedOver:   []PromiseItem{{ID: "browser", Hosts: []string{}}},
			Files:        []PromiseFile{{ID: "state", Group: "program", Secret: "no", Paths: []string{`C:\Users\anne\AppData\Local\plainhome-ai-connector\state.json`}}},
			Asks:         []PromiseAsk{{ID: "safety_backup", Level: "control"}, {ID: "ssh_app", Level: "full"}},
			Kept:         []PromiseKept{{ID: "language_flag", Store: "local_storage", Names: []string{"plainhome-ai-connector.lang-chosen"}}},
			Outside:      []string{"web_view", "system"},
			Window: PromiseWindow{Backend: "webview2", Maker: "Microsoft", Date: "2026-11-23", Status: "measured",
				Items: []PromiseWindowItem{{ID: "config_service", Host: "config.edge.skype.com", What: "One request at start.", Result: "Seen once."}}},
			LogFile: `C:\Users\anne\AppData\Local\plainhome-ai-connector\plainhome-ai-connector.log`,
		}},
		{"PromiseView_min", PromiseView{System: "linux", Destinations: []PromiseItem{}, Links: []PromiseItem{}, HandedOver: []PromiseItem{},
			Files: []PromiseFile{}, Asks: []PromiseAsk{}, Kept: []PromiseKept{}, Outside: []string{}, Window: PromiseWindow{Backend: "none", Maker: "", Date: "", Status: "not_applicable", Items: []PromiseWindowItem{}}}},
		{"PromiseAsk", PromiseAsk{ID: "ssh_app", Level: "full"}},
		{"PromiseKept", PromiseKept{ID: "session_cookie", Store: "cookie", Names: []string{"has_session_<port>"}}},
		{"PromiseKept_min", PromiseKept{ID: "clipboard", Store: "clipboard", Names: []string{}}},
		{"PromiseItem", PromiseItem{ID: "ha_image_list", Hosts: []string{"version.home-assistant.io:443"}}},
		{"PromiseItem_min", PromiseItem{ID: "home_assistant", Hosts: []string{}}},
		{"PromiseFile", PromiseFile{ID: "workdir", Group: "change", Secret: "ha_config", Paths: []string{"/home/anne/ha-config/"}}},
		{"PromiseFile_min", PromiseFile{ID: "webview_data", Group: "program", Secret: "maybe", Paths: []string{}}},
		{"PromiseWindow", PromiseWindow{Backend: "webkit", Maker: "Apple", Date: "", Status: "not_measured", Items: []PromiseWindowItem{}}},
		{"PromiseWindowItem", PromiseWindowItem{ID: "components", Host: "msedge.b.tlu.dl.delivery.mp.microsoft.com", What: "A download of about 22 MB.", Result: "Seen on the first start."}},
		{"PromiseWindowItem_min", PromiseWindowItem{ID: "usage_statistics", What: "Usage statistics.", Result: "None seen."}},
		{"_enums", parsedSource(nil).enums},
	}
}

// source is types.go read back through go/parser, so the registry of struct
// types and the enum value lists cannot drift from the code.
type source struct {
	structs []string            // exported struct type names
	enums   map[string][]string // enum type -> constant values, in source order
}

func parsedSource(t *testing.T) source {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "types.go", nil, 0)
	if err != nil {
		if t != nil {
			t.Fatal(err)
		}
		panic(err)
	}
	src := source{enums: map[string][]string{}}
	stringTypes := map[string]bool{}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, sp := range gd.Specs {
			ts := sp.(*ast.TypeSpec)
			switch ty := ts.Type.(type) {
			case *ast.StructType:
				if ts.Name.IsExported() {
					src.structs = append(src.structs, ts.Name.Name)
				}
			case *ast.Ident:
				if ty.Name == "string" {
					stringTypes[ts.Name.Name] = true
					src.enums[ts.Name.Name] = []string{}
				}
			}
		}
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			id, ok := vs.Type.(*ast.Ident)
			if !ok || !stringTypes[id.Name] {
				continue
			}
			v, err := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				panic(err)
			}
			src.enums[id.Name] = append(src.enums[id.Name], v)
		}
	}
	return src
}

func render(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	out.WriteString("{\n")
	exs := examples()
	for i, e := range exs {
		var raw bytes.Buffer
		enc := json.NewEncoder(&raw)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(e.value); err != nil {
			t.Fatal(err)
		}
		var ind bytes.Buffer
		if err := json.Indent(&ind, bytes.TrimSpace(raw.Bytes()), "  ", "  "); err != nil {
			t.Fatal(err)
		}
		key, _ := json.Marshal(e.name)
		out.WriteString("  " + string(key) + ": " + ind.String())
		if i < len(exs)-1 {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("}\n")
	return out.Bytes()
}

func TestExamplesFile(t *testing.T) {
	got := render(t)
	if *update {
		if err := os.WriteFile(filepath.FromSlash(examplesPath), got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(filepath.FromSlash(examplesPath))
	if err != nil {
		t.Fatalf("read examples.json: %v (run: go test ./internal/api/ -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("wizard/src/api/examples.json is out of date; run: go test ./internal/api/ -update")
	}
}

func TestExamplesHaveNoNull(t *testing.T) {
	if strings.Contains(string(render(t)), "null") {
		t.Fatal("an example marshals a null; non-optional collections must be [] or {}")
	}
}

// A zero value of every type with collections must, once normalized, marshal
// with no null anywhere.
func TestZeroValuesNormalizeWithoutNull(t *testing.T) {
	cases := map[string]any{
		"Catalog":             new(Catalog).Normalize(),
		"State":               new(State).Normalize(),
		"CheckResult":         new(CheckResult).Normalize(),
		"ExposeView":          new(ExposeView).Normalize(),
		"ConnectRequest":      new(ConnectRequest).Normalize(),
		"Change":              new(Change).Normalize(),
		"AppliedChange":       new(AppliedChange).Normalize(),
		"ConnectResult":       new(ConnectResult).Normalize(),
		"BackupsView":         new(BackupsView).Normalize(),
		"JournalEntry":        new(JournalEntry).Normalize(),
		"BackupsApplyRequest": new(BackupsApplyRequest).Normalize(),
		"UndoRequest":         new(UndoRequest).Normalize(),
		"DiscoverResponse":    new(DiscoverResponse).Normalize(),
		"AssistantsResponse":  new(AssistantsResponse).Normalize(),
		"PlanResponse":        new(PlanResponse).Normalize(),
		"JournalResponse":     new(JournalResponse).Normalize(),
		"UndoResponse":        new(UndoResponse).Normalize(),
		"InstallView":         new(InstallView).Normalize(),
		"ConnectEvent":        new(ConnectEvent).Normalize(),
		"PromiseView":         new(PromiseView).Normalize(),
	}
	for name, v := range cases {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(name, err)
		}
		if bytes.Contains(b, []byte("null")) {
			t.Errorf("%s: zero value marshals a null: %s", name, b)
		}
	}
	// And the control: without Normalize, a null does appear (the test can fail).
	b, _ := json.Marshal(PlanResponse{})
	if !bytes.Contains(b, []byte("null")) {
		t.Fatal("control failed: un-normalized zero value should contain null")
	}
}

func TestStepOrderIsComplete(t *testing.T) {
	if len(StepOrder) != 11 || StepOrder[0] != StepWelcome || StepOrder[1] != StepInstall || StepOrder[10] != StepDone {
		t.Fatalf("StepOrder wrong: %v", StepOrder)
	}
}

func TestAppliedChangeIsFlat(t *testing.T) {
	b, _ := json.Marshal(AppliedChange{Change: minChange, OK: true})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"kind", "target", "text", "params", "ok"} {
		if _, ok := m[k]; !ok {
			t.Errorf("AppliedChange JSON missing top-level %q: %s", k, b)
		}
	}
}

// Every exported struct in types.go has a full example, and every example
// belongs to such a struct: a type added on one side only fails here.
func TestEveryTypeHasAnExample(t *testing.T) {
	src := parsedSource(t)
	have := map[string]bool{}
	for _, e := range examples() {
		if e.name == "_enums" {
			continue
		}
		base := strings.TrimSuffix(e.name, "_min")
		have[base] = true
		known := false
		for _, n := range src.structs {
			known = known || n == base
		}
		if !known {
			t.Errorf("example %q has no exported struct type in types.go", e.name)
		}
	}
	for _, n := range src.structs {
		if !have[n] {
			t.Errorf("type %s has no entry in examples()", n)
		}
	}
	// Every example must match the type it is named after.
	for _, e := range examples() {
		if e.name == "_enums" {
			continue
		}
		if got := reflect.TypeOf(e.value).Name(); got != strings.TrimSuffix(e.name, "_min") {
			t.Errorf("example %q holds a %s", e.name, got)
		}
	}
}

func TestEnumListsComplete(t *testing.T) {
	src := parsedSource(t)
	want := []string{"AccessLevel", "AssistantFound", "AssistantID", "BackupState", "ChangeKind", "EntryState", "InstallState", "McpEntry", "McpScope", "PlanNeed", "Severity", "StepID", "StepStatus"}
	var got []string
	for k := range src.enums {
		got = append(got, k)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("string enums in types.go = %v, want %v (a new enum needs a TS list and an entry in examples.test.ts)", got, want)
	}
	var order []string
	for _, id := range StepOrder {
		order = append(order, string(id))
	}
	if !reflect.DeepEqual(order, src.enums["StepID"]) {
		t.Fatalf("StepOrder %v differs from the StepID constants %v", order, src.enums["StepID"])
	}
}

// Normalize must also fix nil collections nested inside non-empty values.
func TestNormalizeNestedNils(t *testing.T) {
	cases := map[string]any{
		"ExposeView":      new(ExposeView).withGroups(),
		"ConnectResult":   &ConnectResult{Changes: []AppliedChange{{}}},
		"PlanResponse":    &PlanResponse{Changes: []Change{{Kind: ChangeToken}}},
		"JournalResponse": &JournalResponse{Entries: []JournalEntry{{ID: "x"}}},
		"ConnectEvent":    &ConnectEvent{},
	}
	cases["ExposeView"].(*ExposeView).Normalize()
	cases["ConnectResult"].(*ConnectResult).Normalize()
	cases["PlanResponse"].(*PlanResponse).Normalize()
	cases["JournalResponse"].(*JournalResponse).Normalize()
	cases["ConnectEvent"].(*ConnectEvent).Normalize()
	for name, v := range cases {
		b, _ := json.Marshal(v)
		if bytes.Contains(b, []byte("null")) {
			t.Errorf("%s: nested nil survived Normalize: %s", name, b)
		}
	}
	b, _ := json.Marshal(&ExposeView{Other: []ExposeGroup{{Domain: "light"}}})
	if !bytes.Contains(b, []byte("null")) {
		t.Fatal("control failed: nested nil should marshal as null before Normalize")
	}
}

func (e *ExposeView) withGroups() *ExposeView {
	e.Other = []ExposeGroup{{Domain: "light"}}
	e.Rooms = []ExposeRoom{{Devices: []ExposeDevice{{}}}}
	e.Locks.Devices = []ExposeDevice{{}}
	return e
}

func boolPtr(b bool) *bool { return &b }
