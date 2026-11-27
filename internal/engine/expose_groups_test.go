package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

func ids(es []api.ExposeEntity) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.EntityID)
	}
	return out
}

func findEntity(t *testing.T, v api.ExposeView, id string) api.ExposeEntity {
	t.Helper()
	for _, e := range v.All() {
		if e.EntityID == id {
			return e
		}
	}
	t.Fatalf("%s is not in the view", id)
	return api.ExposeEntity{}
}

// A house: rooms, devices with sensors, a lock actuator whose sensors look harmless, a loose alarm.
func houseEntities() []entity {
	reg := func(id, name, dev, devName, area, areaName, cat, platform string) entity {
		return entity{ID: id, Name: name, InRegistry: true, Platform: platform, Category: cat,
			DeviceID: dev, DeviceName: devName, AreaID: area, AreaName: areaName}
	}
	return []entity{
		reg("light.kitchen_lamp", "Kitchen lamp", "dLamp", "Kitchen lamp", "kitchen", "Kitchen", "", "hue"),
		reg("sensor.fridge_temp", "Fridge temperature", "dFridge", "Fridge", "kitchen", "Kitchen", "", "zha"),
		reg("sensor.fridge_signal", "Fridge signal", "dFridge", "Fridge", "kitchen", "Kitchen", "diagnostic", "zha"),
		reg("switch.fridge_child_lock", "Fridge child lock", "dFridge", "Fridge", "kitchen", "Kitchen", "config", "zha"),
		reg("sensor.tower_cpu", "Tower CPU", "dTower", "Tower", "", "", "", "systemmonitor"),
		reg("sensor.attic_temp", "Attic temperature", "dAttic", "Attic sensor", "attic", "Attic", "", "zha"),
		// the door: a lock plus things that look like plain sensors
		reg("lock.front_door", "Front door", "dDoor", "Aqara door lock", "hall", "Hall", "", "zha"),
		reg("sensor.front_door_actuator", "Actuator", "dDoor", "Aqara door lock", "hall", "Hall", "", "zha"),
		reg("sensor.front_door_battery", "Door battery", "dDoor", "Aqara door lock", "hall", "Hall", "diagnostic", "zha"),
		reg("light.hall", "Hall light", "dHallLamp", "Hall light", "hall", "Hall", "", "hue"),
		{ID: "alarm_control_panel.house", Name: "House alarm"},
		{ID: "lock.shed", Name: "Shed lock"},
		{ID: "scene.film", Name: "Film"},
		{ID: "light.yaml_lamp", Name: "Yaml lamp"},
		{ID: "sensor.yaml_temp", Name: "Yaml temp"},
		{ID: "stt.whisper", Name: "Whisper"},
		reg("light.shared_lamp", "Shared lamp", "dShared", "Shared lamp", "kitchen", "Kitchen", "", "hue"),
	}
}

func TestExposeViewGroupsByRoomAndDevice(t *testing.T) {
	list := houseEntities()
	for i := range list {
		if list[i].ID == "light.shared_lamp" {
			list[i].Exposed = true
		}
	}
	v := buildExposeView(list)
	if got := ids(v.Shared); !slices.Equal(got, []string{"light.shared_lamp"}) {
		t.Errorf("shared %v", got)
	}
	var rooms []string
	for _, r := range v.Rooms {
		rooms = append(rooms, r.ID)
	}
	// by name, the devices without a room last; the door's device is in the locks group, not in the hall
	if want := []string{"attic", "hall", "kitchen", ""}; !slices.Equal(rooms, want) {
		t.Fatalf("rooms %v, want %v", rooms, want)
	}
	kitchen := v.Rooms[2]
	if kitchen.Name != "Kitchen" || len(kitchen.Devices) != 2 || kitchen.Devices[0].Name != "Fridge" || kitchen.Devices[1].Name != "Kitchen lamp" {
		t.Fatalf("kitchen %+v", kitchen)
	}
	fridge := kitchen.Devices[0]
	if got := ids(fridge.Entities); !slices.Equal(got, []string{"sensor.fridge_temp"}) {
		t.Errorf("fridge entries %v", got)
	}
	if got := ids(fridge.More); !slices.Equal(got, []string{"switch.fridge_child_lock", "sensor.fridge_signal"}) {
		t.Errorf("fridge more %v", got)
	}
	// the shared lamp is only in Shared; its device has nothing left to pick
	for _, d := range kitchen.Devices {
		if d.ID == "dShared" {
			t.Error("a device with everything shared is listed")
		}
	}
	if r := v.Rooms[3]; r.Name != "" || len(r.Devices) != 1 || r.Devices[0].Name != "Tower" {
		t.Errorf("no-room devices %+v", r)
	}
	// without a device: Other, by kind; a lock without a device is in the locks group, not here
	var other []string
	for _, g := range v.Other {
		other = append(other, g.Domain)
	}
	if want := []string{"light", "sensor", "scene"}; !slices.Equal(other, want) {
		t.Errorf("other kinds %v, want %v", other, want)
	}
	// every entry is once in the view
	seen := map[string]int{}
	for _, e := range v.All() {
		seen[e.EntityID]++
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("%s listed %d times", id, n)
		}
	}
	if _, ok := seen["stt.whisper"]; ok {
		t.Error("a kind the picker does not offer is listed")
	}
}

func TestLocksGroupHoldsWholeDevices(t *testing.T) {
	v := buildExposeView(houseEntities())
	if len(v.Locks.Devices) != 1 || v.Locks.Devices[0].ID != "dDoor" {
		t.Fatalf("locks devices %+v", v.Locks.Devices)
	}
	door := v.Locks.Devices[0]
	// the sensors of the door device are in it, ordinary and diagnostic, and nowhere else
	if got := ids(door.Entities); !slices.Equal(got, []string{"sensor.front_door_actuator", "lock.front_door"}) {
		t.Errorf("door entries %v", got)
	}
	if got := ids(door.More); !slices.Equal(got, []string{"sensor.front_door_battery"}) {
		t.Errorf("door more %v", got)
	}
	if got := ids(v.Locks.Loose); !slices.Equal(got, []string{"alarm_control_panel.house", "lock.shed"}) {
		t.Errorf("loose locks and alarms %v", got)
	}
	for _, r := range v.Rooms {
		for _, d := range r.Devices {
			if d.ID == "dDoor" {
				t.Error("the door device is also in a room")
			}
		}
	}
	// nothing in it is pre-ticked, not even the plain sensor that would be anywhere else
	for _, e := range slices.Concat(door.Entities, door.More, v.Locks.Loose) {
		if e.Preselected {
			t.Errorf("%s is pre-ticked in the locks group", e.EntityID)
		}
	}
	// the same sensor outside a lock device is pre-ticked
	if !findEntity(t, v, "sensor.fridge_temp").Preselected {
		t.Error("an everyday sensor is not pre-ticked")
	}
	if !findEntity(t, v, "light.hall").Preselected {
		t.Error("a light is not pre-ticked")
	}
}

func TestLocksGroupKeepsAnAlreadySharedLockDevicesOtherEntriesTogether(t *testing.T) {
	list := houseEntities()
	for i := range list {
		if list[i].ID == "lock.front_door" {
			list[i].Exposed = true
		}
	}
	v := buildExposeView(list)
	// the lock is shared: it is listed as shared, and its sensors stay in the locks group
	if got := ids(v.Shared); !slices.Equal(got, []string{"lock.front_door"}) {
		t.Errorf("shared %v", got)
	}
	if len(v.Locks.Devices) != 1 || !slices.Contains(ids(v.Locks.Devices[0].Entities), "sensor.front_door_actuator") {
		t.Errorf("locks devices %+v", v.Locks.Devices)
	}
}

func TestDiagnosticEntriesAreNeverPreselected(t *testing.T) {
	v := buildExposeView(houseEntities())
	for _, e := range v.All() {
		if e.Diagnostic && e.Preselected {
			t.Errorf("%s is diagnostic and pre-ticked", e.EntityID)
		}
	}
	if !findEntity(t, v, "sensor.fridge_signal").Diagnostic || !findEntity(t, v, "switch.fridge_child_lock").Diagnostic {
		t.Error("diagnostic and configuration entries are not marked")
	}
	// a light Home Assistant files as configuration is not pre-ticked either
	v = buildExposeView([]entity{{ID: "light.x", Name: "X", InRegistry: true, Category: "config", DeviceID: "d", DeviceName: "D"}})
	if findEntity(t, v, "light.x").Preselected {
		t.Error("a configuration light is pre-ticked")
	}
}

func TestExposeEntriesSayTheirKindAndRisk(t *testing.T) {
	v := buildExposeView(houseEntities())
	for id, want := range map[string]string{"sensor.tower_cpu": "read", "light.hall": "onoff", "lock.shed": "unlock", "scene.film": "run", "alarm_control_panel.house": "alarm"} {
		if got := findEntity(t, v, id).Kind; got != want {
			t.Errorf("%s kind %q, want %q", id, got, want)
		}
	}
	if !findEntity(t, v, "switch.fridge_child_lock").Risky || findEntity(t, v, "sensor.tower_cpu").Risky {
		t.Error("risk marks are wrong")
	}
	for _, e := range v.All() {
		if e.Risky && e.Preselected {
			t.Errorf("%s risky and pre-ticked", e.EntityID)
		}
		if e.Device == "" && e.EntityID == "sensor.fridge_temp" {
			t.Error("the device name is missing")
		}
	}
}

// Fifteen hundred entries group quickly and every one is listed once.
func TestExposeViewWithManyEntities(t *testing.T) {
	var list []entity
	for i := 0; i < 1500; i++ {
		d := i / 5
		list = append(list, entity{ID: fmt.Sprintf("sensor.e%d", i), Name: fmt.Sprintf("Entry %d", i), InRegistry: true,
			DeviceID: fmt.Sprintf("d%d", d), DeviceName: fmt.Sprintf("Device %d", d), AreaID: fmt.Sprintf("a%d", d%10), AreaName: fmt.Sprintf("Room %d", d%10)})
	}
	v := buildExposeView(list)
	if n := len(v.All()); n != 1500 {
		t.Fatalf("%d entries", n)
	}
}

func TestEngineExposeViewIsTheGroupedView(t *testing.T) {
	r := newRig(t)
	r.f.ents = houseEntities()
	r.toConnect()
	v := must(r.e.ExposeView(context.Background()))
	if len(v.Locks.Devices) != 1 || len(v.Rooms) == 0 {
		t.Fatalf("%+v", v)
	}
}

func TestBackupLocationsFromHomeAssistantsOwnSettings(t *testing.T) {
	agents := []backupAgent{{ID: "hassio.local", Name: "This system"}, {ID: "cloud.cloud", Name: "Home Assistant Cloud"},
		{ID: "onedrive.01", Name: "OneDrive (a@b)"}, {ID: "google_drive.02", Name: "Google Drive (a@b)"},
		{ID: "hassio.nas", Name: "nas"}, {ID: "synology_dsm.9", Name: "Synology"}}
	cases := []struct {
		name  string
		cfg   backupConfig
		kinds []string
		where string
	}{
		{"only Home Assistant itself", backupConfig{Recurrence: "daily", AgentIDs: []string{"hassio.local"}}, []string{"local"}, api.WhereLocalOnly},
		{"Container's local agent", backupConfig{Recurrence: "daily", AgentIDs: []string{"backup.local"}}, []string{"local"}, api.WhereLocalOnly},
		{"a place outside", backupConfig{Recurrence: "daily", AgentIDs: []string{"hassio.local", "google_drive.02"}}, []string{"local", "google_drive"}, api.WhereOutside},
		{"all kinds", backupConfig{Recurrence: "daily", AgentIDs: []string{"cloud.cloud", "onedrive.01", "hassio.nas", "synology_dsm.9"}}, []string{"cloud", "onedrive", "network", "other"}, api.WhereOutside},
		{"ticked but Home Assistant does not offer it (signed out of the Cloud)", backupConfig{Recurrence: "daily", AgentIDs: []string{"hassio.local", "gone.cloud"}}, []string{"local", "other"}, api.WhereLocalOnly},
		{"one offered, one not", backupConfig{Recurrence: "daily", AgentIDs: []string{"hassio.local", "gone.cloud", "onedrive.01"}}, []string{"local", "other", "onedrive"}, api.WhereOutside},
		{"automatic backups off", backupConfig{Recurrence: "never", AgentIDs: []string{"hassio.local"}}, nil, ""},
		{"no place at all", backupConfig{Recurrence: "daily"}, nil, ""},
	}
	for _, c := range cases {
		locs, where := backupLocations(c.cfg, agents)
		var kinds []string
		for _, l := range locs {
			kinds = append(kinds, l.Kind)
		}
		if !slices.Equal(kinds, c.kinds) || where != c.where {
			t.Errorf("%s: kinds %v where %q, want %v %q", c.name, kinds, where, c.kinds, c.where)
		}
	}
	// availability: only what Home Assistant offers now is available
	un, _ := backupLocations(backupConfig{Recurrence: "daily", AgentIDs: []string{"hassio.local", "cloud.gone", "onedrive.01"}}, agents)
	if !un[0].Available || un[1].Available || !un[2].Available {
		t.Errorf("availability %+v", un)
	}
	// names are Home Assistant's own; an id Home Assistant has no name for is shown as it is
	locs, _ := backupLocations(backupConfig{Recurrence: "daily", AgentIDs: []string{"hassio.nas", "mystery.1"}}, agents)
	if locs[0].Name != "nas" || locs[1].Name != "mystery.1" {
		t.Errorf("names %+v", locs)
	}
}

func TestBackupsViewListsTheLocationsInThreeCases(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		agents []string
		where  string
		n      int
	}{
		{[]string{"backup.local"}, api.WhereLocalOnly, 1},
		{[]string{"backup.local", "onedrive.abc"}, api.WhereOutside, 2},
	} {
		r := newRig(t)
		r.f.bcfg = backupConfig{Recurrence: "daily", AgentIDs: c.agents, AutomaticConfigured: true}
		r.toConnect()
		v := must(r.e.BackupsView(ctx))
		if !v.Existing || v.Where != c.where || len(v.Locations) != c.n {
			t.Errorf("%v: %+v", c.agents, v)
		}
	}
	// nothing set up: no list and no verdict
	r := newRig(t)
	r.toConnect()
	if v := must(r.e.BackupsView(ctx)); len(v.Locations) != 0 || v.Where != "" {
		t.Errorf("nothing set up: %+v", v)
	}
	// where this program sets backups up, the list is there too
	r = newRig(t)
	r.toConnect()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	v := must(r.e.BackupsApply(ctx, true, []string{}))
	if v.Where == "" || len(v.Locations) == 0 {
		t.Errorf("after turning them on: %+v", v)
	}
}

// When the devices cannot be read, nobody can tell a lock's sensors from ordinary ones:
// the list is flat, nothing is pre-ticked, and the view says so.
func TestExposeViewWithoutTheDeviceRegistryPreticksNothing(t *testing.T) {
	list := []entity{
		{ID: "light.kitchen", Name: "Kitchen", InRegistry: true},
		{ID: "sensor.front_door_battery", Name: "Front door battery", InRegistry: true},
		{ID: "lock.front", Name: "Front door", InRegistry: true},
	}
	normal := buildExposeView(list)
	if normal.Ungrouped {
		t.Fatal("a readable list is marked ungrouped")
	}
	pre := 0
	for _, en := range normal.All() {
		if en.Preselected {
			pre++
		}
	}
	if pre == 0 {
		t.Fatal("the control case has nothing pre-ticked: the test proves nothing")
	}
	for i := range list {
		list[i].Ungrouped = true
	}
	v := buildExposeView(list)
	if !v.Ungrouped {
		t.Error("the view does not say that the list could not be grouped")
	}
	for _, en := range v.All() {
		if en.Preselected {
			t.Errorf("%s is pre-ticked although the devices could not be read", en.EntityID)
		}
	}
}

func TestScheduleIsShownWithoutSeconds(t *testing.T) {
	for in, want := range map[string]string{"04:45:00": "daily 04:45", "04:45": "daily 04:45", "23:59:59": "daily 23:59"} {
		if got := scheduleText(backupConfig{Recurrence: "daily", Time: in}); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
