package api

// Normalize helpers: Go marshals nil slices and maps as null, but the contract
// shows them as non-optional, so the TypeScript side expects [] and {}. Call
// Normalize on a value before encoding it (the server's JSON writer should do
// this for every response). Each helper returns its receiver for chaining.

func strs(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func params(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func (c *Catalog) Normalize() *Catalog {
	if c.Languages == nil {
		c.Languages = []Language{}
	}
	if c.Steps == nil {
		c.Steps = []CatalogStep{}
	}
	c.Texts = params(c.Texts)
	if c.Ideas == nil {
		c.Ideas = []Idea{}
	}
	if c.InstallWays == nil {
		c.InstallWays = []InstallWay{}
	}
	for i := range c.InstallWays {
		if c.InstallWays[i].Pages == nil {
			c.InstallWays[i].Pages = []InstallPage{}
		}
	}
	return c
}

func (s *State) Normalize() *State {
	if s.Steps == nil {
		s.Steps = map[StepID]StepStatus{}
	}
	s.Links = params(s.Links)
	if s.CanVisit == nil {
		s.CanVisit = []StepID{}
	}
	return s
}

func (r *CheckResult) Normalize() *CheckResult {
	if r.Problems == nil {
		r.Problems = []Problem{}
	}
	return r
}

func normEntities(l []ExposeEntity) []ExposeEntity {
	if l == nil {
		return []ExposeEntity{}
	}
	return l
}

func normDevices(l []ExposeDevice) []ExposeDevice {
	if l == nil {
		return []ExposeDevice{}
	}
	for i := range l {
		l[i].Entities, l[i].More = normEntities(l[i].Entities), normEntities(l[i].More)
	}
	return l
}

func (e *ExposeView) Normalize() *ExposeView {
	e.Shared = normEntities(e.Shared)
	if e.Rooms == nil {
		e.Rooms = []ExposeRoom{}
	}
	for i := range e.Rooms {
		e.Rooms[i].Devices = normDevices(e.Rooms[i].Devices)
	}
	if e.Other == nil {
		e.Other = []ExposeGroup{}
	}
	for i := range e.Other {
		e.Other[i].Entities = normEntities(e.Other[i].Entities)
	}
	e.Locks.Devices = normDevices(e.Locks.Devices)
	e.Locks.Loose = normEntities(e.Locks.Loose)
	return e
}

func (r *ConnectRequest) Normalize() *ConnectRequest {
	if r.Assistants == nil {
		r.Assistants = []AssistantID{}
	}
	r.Expose = strs(r.Expose)
	r.ConfirmRisky = strs(r.ConfirmRisky)
	if r.ReplaceForeign == nil {
		r.ReplaceForeign = []AssistantID{}
	}
	return r
}

func (c *Change) Normalize() *Change {
	c.Params = params(c.Params)
	return c
}

func (c *AppliedChange) Normalize() *AppliedChange {
	c.Change.Normalize()
	return c
}

func (r *ConnectResult) Normalize() *ConnectResult {
	if r.Changes == nil {
		r.Changes = []AppliedChange{}
	}
	for i := range r.Changes {
		r.Changes[i].Normalize()
	}
	if r.Verify == nil {
		r.Verify = map[string]VerifyResult{}
	}
	return r
}

func (v *BackupsView) Normalize() *BackupsView {
	if v.Agents == nil {
		v.Agents = []BackupAgent{}
	}
	if v.Locations == nil {
		v.Locations = []BackupLocation{}
	}
	return v
}

func (e *JournalEntry) Normalize() *JournalEntry {
	e.Params = params(e.Params)
	return e
}

func (r *BackupsApplyRequest) Normalize() *BackupsApplyRequest {
	r.Agents = strs(r.Agents)
	return r
}

func (r *UndoRequest) Normalize() *UndoRequest {
	r.IDs = strs(r.IDs)
	return r
}

func (r *DiscoverResponse) Normalize() *DiscoverResponse {
	if r.Instances == nil {
		r.Instances = []Instance{}
	}
	return r
}

func (r *AssistantsResponse) Normalize() *AssistantsResponse {
	if r.Assistants == nil {
		r.Assistants = []Assistant{}
	}
	return r
}

func (r *PlanResponse) Normalize() *PlanResponse {
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	for i := range r.Changes {
		r.Changes[i].Normalize()
	}
	return r
}

func (r *JournalResponse) Normalize() *JournalResponse {
	if r.Entries == nil {
		r.Entries = []JournalEntry{}
	}
	for i := range r.Entries {
		r.Entries[i].Normalize()
	}
	return r
}

func (r *UndoResponse) Normalize() *UndoResponse {
	if r.Results == nil {
		r.Results = []UndoResult{}
	}
	return r
}

func (e *ConnectEvent) Normalize() *ConnectEvent {
	e.Change.Normalize()
	return e
}

func (v *InstallView) Normalize() *InstallView {
	if v.Found == nil {
		v.Found = []InstallInstance{}
	}
	return v
}

func (v *PromiseView) Normalize() *PromiseView {
	norm := func(l []PromiseItem) []PromiseItem {
		if l == nil {
			return []PromiseItem{}
		}
		for i := range l {
			l[i].Hosts = strs(l[i].Hosts)
		}
		return l
	}
	v.Destinations, v.Links, v.HandedOver = norm(v.Destinations), norm(v.Links), norm(v.HandedOver)
	if v.Files == nil {
		v.Files = []PromiseFile{}
	}
	for i := range v.Files {
		v.Files[i].Paths = strs(v.Files[i].Paths)
	}
	if v.Asks == nil {
		v.Asks = []PromiseAsk{}
	}
	if v.Kept == nil {
		v.Kept = []PromiseKept{}
	}
	for i := range v.Kept {
		v.Kept[i].Names = strs(v.Kept[i].Names)
	}
	v.Outside = strs(v.Outside)
	if v.Window.Items == nil {
		v.Window.Items = []PromiseWindowItem{}
	}
	return v
}
