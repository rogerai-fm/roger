package webui

// console_media_off_chat_test.go: features/media/media_discovery.feature, "The chat pickers never
// offer a media station as a chat partner" (fix list of 2026-12-13), for the node web console.
// It runs the console's own picker predicates (cut from assets/console.js) under node against a
// /discover feed that carries image and video offers beside chat.

import (
	"encoding/json"
	"os/exec"
	"slices"
	"testing"
)

func TestConsoleChatPickerSkipsMedia(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is needed to run the console's picker code: %v", err)
	}
	offers := `[{"model":"llama3.2","modality":"chat","online":true},
	  {"model":"upper-chat","modality":" Chat ","online":true},
	  {"model":"upper-image","modality":"IMAGE","online":true},
	  {"model":"old-broker","online":true},
	  {"model":"qwen/qwen-image-3","modality":"image","online":true},
	  {"model":"x-ai/grok-imagine-video-1.5","modality":"video","online":true},
	  {"model":"mystery","modality":"music","online":true}]`
	rows := `[{"model":"local-chat","upstream":"u"},
	  {"model":"local-image","upstream":"u","modality":"image"},
	  {"model":"local-video","upstream":"u","modality":"video"}]`
	script := pickerFns(t) + `
const offers = ` + offers + `;
const oneJob = chatOneJobModels(offers);
const market = offers.filter(function (o) {
  return o.model && o.online === true && !oneJob[o.model] && !chatCannotTalk(o.modality, "");
}).map(function (o) { return o.model; });
const local = ` + rows + `.filter(function (r) { return !chatCannotTalk(r.modality, ""); }).map(function (r) { return r.model; });
console.log(JSON.stringify({market: market, local: local}));`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v: %s", err, out)
	}
	var got struct{ Market, Local []string }
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, want := range []string{"llama3.2", "old-broker", "upper-chat"} {
		if !slices.Contains(got.Market, want) {
			t.Errorf("%q is missing from the market picker: %v", want, got.Market)
		}
	}
	for _, no := range []string{"qwen/qwen-image-3", "x-ai/grok-imagine-video-1.5", "mystery", "upper-image"} {
		if slices.Contains(got.Market, no) {
			t.Errorf("%q is offered as a chat partner: %v", no, got.Market)
		}
	}
	if !slices.Equal(got.Local, []string{"local-chat"}) {
		t.Errorf("local picker rows %v, want only local-chat", got.Local)
	}
}
