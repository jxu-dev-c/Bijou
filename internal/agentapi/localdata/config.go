// Package localdata reads the user's data the app keeps on this computer
// (#21), for the bijou CLI when the app does not run and for the app when
// it does: only what it lists here, and never a login, a key or a token.
// It writes nothing.
package localdata

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// Class is how a setting is given out.
type Class uint8

const (
	Public Class = iota
	Secret       // only whether it is set
	URL          // without the user, password and query it may hold
	Args         // a command line: its URLs as URL gives them
	Object       // Fields are what it holds
)

// What a Secret reads as.
const (
	RedactedSet   = "<redacted:set>"
	RedactedUnset = "<redacted:unset>"
)

// Field is one setting of settings.json, by its JSON name, and what the app
// takes when the file does not have it.
type Field struct {
	Name    string
	Class   Class
	Default any
	Fields  []Field
}

// ConfigFields are the settings given out. Any other in the file is left
// out: an upgraded profile's may hold the tokens of platforms since removed.
// internal/app's TestAgentConfigFields holds this to its settings struct.
var ConfigFields = []Field{
	{Name: "loudnessNorm", Default: false},
	{Name: "danmaku", Default: true},
	{Name: "danmakuSpeed", Default: 0.0},
	{Name: "danmakuSize", Default: 0.0},
	{Name: "danmakuWeight", Default: 0},
	{Name: "danmakuStroke", Default: ""},
	{Name: "danmakuOpacity", Default: 0.0},
	{Name: "danmakuArea", Default: 0.0},
	{Name: "danmakuMerge", Default: true},
	{Name: "danmakuBlock", Default: []string{}},
	{Name: "volume", Default: 1.0},
	{Name: "playbackSpeed", Default: 1.0},
	{Name: "speedStep", Default: 0.0},
	{Name: "muted", Default: false},
	{Name: "autoUpdate", Default: true},
	{Name: "theme", Default: ""},
	{Name: "mode", Default: ""},
	{Name: "modeOrder", Default: []string{}},
	{Name: "hiddenModes", Default: []string{}},
	{Name: "edgeDockOff", Default: false},
	{Name: "extPlayer", Default: ""},
	{Name: "extPlayerPath", Default: ""},
	{Name: "extPlayerArgs", Class: Args, Default: ""},
	{Name: "videoExtButton", Default: false},
	{Name: "proxyUrl", Class: URL, Default: ""},
	{Name: "subtitles", Default: true},
	{Name: "subTranslate", Default: false},
	{Name: "subtitleSize", Default: 0.0},
	{Name: "seeThrough", Default: 0.0},
	{Name: "closeToTray", Default: false},
	{Name: "blurAction", Default: ""},
	{Name: "clearScreen", Default: false},
	{Name: "commentsBelow", Default: false},
	{Name: "commentsHeight", Default: 0.0},
	{Name: "splitSources", Default: false},
	{Name: "dockLabels", Default: false},
	{Name: "dockAway", Default: false},
	{Name: "companion", Default: false},
	{Name: "uiScale", Default: 0.0},
	{Name: "ytQuality", Default: 0},
	{Name: "ytTheater", Default: false},
	{Name: "ytAudioLang", Default: ""},
	{Name: "aiSub", Class: Object, Fields: []Field{
		{Name: "baseUrl", Class: URL, Default: ""},
		{Name: "apiKey", Class: Secret, Default: ""},
		{Name: "model", Default: ""},
		{Name: "language", Default: ""},
		{Name: "translateMode", Default: ""},
		{Name: "targetLang", Default: ""},
		{Name: "bilingual", Default: false},
		{Name: "llmBaseUrl", Class: URL, Default: ""},
		{Name: "llmApiKey", Class: Secret, Default: ""},
		{Name: "llmModel", Default: ""},
	}},
	{Name: "aiSubAuto", Default: false},
	{Name: "lang", Default: ""},
	{Name: "agentRead", Default: false},
	{Name: "agentControl", Default: false},
	{Name: "chatOff", Default: false},
	{Name: "chatAgent", Default: ""},
	{Name: "chatPicks", Default: map[string]map[string]string{}},
	{Name: "homeGridDensity", Default: ""},
	{Name: "ytGridDensity", Default: ""},
	{Name: "biliGridDensity", Default: ""},
	{Name: "biliWatchLayout", Default: ""},
	{Name: "biliSponsor", Default: false},
	{Name: "biliSponsorServer", Class: URL, Default: ""},
	{Name: "biliSponsorPolicy", Default: map[string]string{}},
	{Name: "keyBindings", Default: map[string]string{}},
	{Name: "modeSpeeds", Default: map[string]float64{}},
}

// Config is the setting at key, a dotted path as aiSub.model, or every one
// for "", out of settings.json's bytes; nil bytes are a first launch's, and
// damaged ones leave the defaults, as the app reads them.
func Config(raw []byte, key string, live bool) (agentapi.Config, error) {
	out := agentapi.Config{Schema: agentapi.ConfigSchema, Live: live, Key: key}
	out.Value = object(raw, ConfigFields)
	if key == "" {
		return out, nil
	}
	for _, name := range strings.Split(key, ".") {
		v, ok := member(out.Value, name)
		if !ok {
			return out, agentapi.NewError(agentapi.CodeBadRequest, fmt.Sprintf("没有 %q 这个设置项", key))
		}
		out.Value = v
	}
	return out, nil
}

// member is what v, an object of Config's, holds by name.
func member(v any, name string) (any, bool) {
	m := reflect.ValueOf(v)
	if m.Kind() != reflect.Map {
		return nil, false
	}
	e := m.MapIndex(reflect.ValueOf(name))
	if !e.IsValid() {
		return nil, false
	}
	return e.Interface(), true
}

func object(raw []byte, fields []Field) map[string]any {
	var got map[string]json.RawMessage
	_ = json.Unmarshal(raw, &got)
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		out[f.Name] = f.value(got[f.Name])
	}
	return out
}

func (f Field) value(raw json.RawMessage) any {
	if f.Class == Object {
		return object(raw, f.Fields)
	}
	v := f.Default
	if len(raw) > 0 && string(raw) != "null" {
		p := reflect.New(reflect.TypeOf(f.Default))
		if json.Unmarshal(raw, p.Interface()) == nil {
			v = p.Elem().Interface()
		}
	}
	s, _ := v.(string)
	switch f.Class {
	case Secret:
		if strings.TrimSpace(s) == "" {
			return RedactedUnset
		}
		return RedactedSet
	case URL:
		return agentapi.PublicURL(s)
	case Args:
		return agentapi.PublicText(s)
	}
	return v
}
