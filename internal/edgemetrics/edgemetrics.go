// Package edgemetrics serves an Edge's numbers to outside dashboards in the Prometheus text
// exposition format (features/edge/metrics_export.feature). It is the format and the read-only
// HTTP face; what an Edge IS comes from the caller as a Snapshot, so this package holds no secret
// and reads no file.
//
// The states are internal/edgescene's, by name: the terminal, the console and an outside dashboard
// never disagree about what a device is doing.
package edgemetrics

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"rogerai.fm/roger/v7/internal/edgescene"
)

// ContentType is the Prometheus text exposition format every scraper accepts.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

// MaxModels bounds the model label: past it a model is counted under OtherModel, so no number of
// band names can grow the label set without limit.
const (
	MaxModels  = 100
	OtherModel = "other"
)

// Device is one device on the Edge. A reading the device never reported is nil: absent, never 0.
type Device struct {
	Label    string // a short opaque id, or the owner's name for it when the owner opted in
	Kind     string
	Version  string
	State    edgescene.State
	LastSeen time.Time // zero when it was never heard

	CPUTempC, Load1, DiskUsed, MemUsed, Battery *float64
	Models                                      *int // models on air
}

// StandingKey is one group of standing calls: the rule's metric, and whether it was answered.
type StandingKey struct {
	Rule     string
	Answered bool
}

// SessionKey is one group of carried sessions.
type SessionKey struct{ Model, Outcome string }

// Snapshot is everything one scrape serves.
type Snapshot struct {
	At       time.Time
	Devices  []Device
	Standing map[StandingKey]int
	Raised   map[string]uint64
	Sessions map[SessionKey]uint64
}

// Dark reports whether a state is one in which a device is not heard: its last readings are from
// before it went dark, and a reading from before it went dark is not a reading.
func Dark(s edgescene.State) bool { return s == edgescene.Dark || s == edgescene.NewDark }

// counted are the states a device ON the Edge can be in, in status order. Nearby is not one of
// them: a device seen on the network is not on the Edge.
var counted = []edgescene.State{edgescene.Trouble, edgescene.NewDark, edgescene.Heard, edgescene.Air, edgescene.Dark}

// escape writes a label value: backslash, quote and newline are the format's three escapes.
var escape = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// clean is a label value that cannot break a line or grow without limit: the three escapes, every
// other control character dropped, and no more than maxLabel runes.
func clean(v string) string {
	v = strings.Map(func(r rune) rune {
		if r != '\n' && (r < 0x20 || r == 0x7f) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(v, ""))
	if r := []rune(v); len(r) > maxLabel {
		v = string(r[:maxLabel])
	}
	return escape.Replace(v)
}

func num(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

type family struct {
	name, kind, help string
	lines            []string
}

func (f *family) add(v string, labels ...string) {
	var b strings.Builder
	b.WriteString(f.name)
	for i := 0; i+1 < len(labels); i += 2 {
		if i == 0 {
			b.WriteByte('{')
		} else {
			b.WriteByte(',')
		}
		b.WriteString(labels[i] + `="` + clean(labels[i+1]) + `"`)
	}
	if len(labels) > 0 {
		b.WriteByte('}')
	}
	f.lines = append(f.lines, b.String()+" "+v)
}

// Render is the snapshot in the text format. Every family has its HELP and TYPE lines, served even
// when it has no sample, so a dashboard built on an empty Edge still finds its metrics.
func Render(s Snapshot) []byte {
	info := &family{name: "roger_edge_device_info", kind: "gauge", help: "A device on this Edge, its kind and its roger version. Always 1."}
	state := &family{name: "roger_edge_device_state", kind: "gauge", help: "What a device is doing: 1 for the state it is in, 0 for the others."}
	seen := &family{name: "roger_edge_device_last_seen_timestamp_seconds", kind: "gauge", help: "When the Edge last heard a device, in Unix seconds."}
	temp := &family{name: "roger_edge_device_cpu_temperature_celsius", kind: "gauge", help: "A device's processor temperature. Absent when it reports none or is dark."}
	load := &family{name: "roger_edge_device_load1", kind: "gauge", help: "A device's one-minute load average. Absent when it reports none or is dark."}
	disk := &family{name: "roger_edge_device_disk_used_ratio", kind: "gauge", help: "A device's fullest disk, 0 to 1. Absent when it reports none or is dark."}
	mem := &family{name: "roger_edge_device_memory_used_ratio", kind: "gauge", help: "A device's memory in use, 0 to 1. Absent when it reports none or is dark."}
	batt := &family{name: "roger_edge_device_battery_ratio", kind: "gauge", help: "A device's battery charge, 0 to 1. Absent when it reports none or is dark."}
	models := &family{name: "roger_edge_device_models_on_air", kind: "gauge", help: "How many models a device has on air. Absent when it is dark."}
	fleet := &family{name: "roger_edge_devices", kind: "gauge", help: "The devices on this Edge, counted by state."}
	standing := &family{name: "roger_edge_alerts_standing", kind: "gauge", help: "Alerts standing now, by rule and by whether somebody answered."}
	raised := &family{name: "roger_edge_alerts_raised_total", kind: "counter", help: "Alerts raised since this Edge began counting, by rule."}
	sessions := &family{name: "roger_edge_sessions_total", kind: "counter", help: "Sessions this Edge carried since it began counting, by model and outcome."}
	scrape := &family{name: "roger_edge_scrape_timestamp_seconds", kind: "gauge", help: "When the Edge's record was read for this response, in Unix seconds."}

	devs := append([]Device(nil), s.Devices...)
	sort.SliceStable(devs, func(i, j int) bool { return devs[i].Label < devs[j].Label })
	counts := map[edgescene.State]int{}
	reading := func(f *family, d Device, v *float64) {
		if v != nil && !Dark(d.State) {
			f.add(num(*v), "device", d.Label)
		}
	}
	for _, d := range devs {
		counts[d.State]++
		info.add("1", "device", d.Label, "kind", d.Kind, "roger_version", d.Version)
		for st := edgescene.State(0); st < edgescene.Count; st++ {
			v := "0"
			if st == d.State {
				v = "1"
			}
			state.add(v, "device", d.Label, "state", edgescene.Names[st])
		}
		if !d.LastSeen.IsZero() {
			seen.add(strconv.FormatInt(d.LastSeen.Unix(), 10), "device", d.Label)
		}
		reading(temp, d, d.CPUTempC)
		reading(load, d, d.Load1)
		reading(disk, d, d.DiskUsed)
		reading(mem, d, d.MemUsed)
		reading(batt, d, d.Battery)
		if d.Models != nil && !Dark(d.State) {
			models.add(strconv.Itoa(*d.Models), "device", d.Label)
		}
	}
	for _, st := range counted {
		fleet.add(strconv.Itoa(counts[st]), "state", edgescene.Names[st])
	}

	sk := make([]StandingKey, 0, len(s.Standing))
	for k := range s.Standing {
		sk = append(sk, k)
	}
	sort.Slice(sk, func(i, j int) bool {
		if sk[i].Rule != sk[j].Rule {
			return sk[i].Rule < sk[j].Rule
		}
		return !sk[i].Answered && sk[j].Answered
	})
	for _, k := range sk {
		standing.add(strconv.Itoa(s.Standing[k]), "rule", k.Rule, "answered", strconv.FormatBool(k.Answered))
	}
	rk := make([]string, 0, len(s.Raised))
	for k := range s.Raised {
		rk = append(rk, k)
	}
	sort.Strings(rk)
	for _, k := range rk {
		raised.add(strconv.FormatUint(s.Raised[k], 10), "rule", k)
	}
	ses := make([]SessionKey, 0, len(s.Sessions))
	for k := range s.Sessions {
		ses = append(ses, k)
	}
	sort.Slice(ses, func(i, j int) bool {
		if ses[i].Model != ses[j].Model {
			return ses[i].Model < ses[j].Model
		}
		return ses[i].Outcome < ses[j].Outcome
	})
	for _, k := range ses {
		sessions.add(strconv.FormatUint(s.Sessions[k], 10), "model", k.Model, "outcome", k.Outcome)
	}
	scrape.add(strconv.FormatInt(s.At.Unix(), 10))

	var b bytes.Buffer
	for _, f := range []*family{info, state, seen, temp, load, disk, mem, batt, models, fleet, standing, raised, sessions, scrape} {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", f.name, f.help, f.name, f.kind)
		for _, l := range f.lines {
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}
