// Package uicatalog validates screen specs uploaded by agents against the app catalog. The original is catalog.json in this folder; the app has a copy.
package uicatalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

//go:embed catalog.json
var Raw []byte

type prop struct {
	Kind      string   `json:"kind"`
	Required  bool     `json:"required"`
	Values    []string `json:"values"`
	Fields    []string `json:"fields"`
	Data      bool     `json:"data"` // a text prop that also takes {"$data": …}
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`
	Integer   bool     `json:"integer"`
	MaxLength int      `json:"maxLength"`
	MinItems  int      `json:"minItems"`
	MaxItems  int      `json:"maxItems"`
}

type catalog struct {
	Limits struct {
		MaxBlocks      int     `json:"maxBlocks"`
		MaxSpecBytes   int     `json:"maxSpecBytes"`
		MaxVisibleTabs int     `json:"maxVisibleTabs"`
		MaxScreens     int     `json:"maxScreens"`
		MaxDataBytes   int     `json:"maxDataBytes"`
		MaxDataBundles int     `json:"maxDataBundles"`
		MaxTextLength  int     `json:"maxTextLength"`
		MaxItems       int     `json:"maxItems"`
		MaxNumber      float64 `json:"maxNumber"`
		MaxSheetBlocks int     `json:"maxSheetBlocks"`
		MaxEntries     int     `json:"maxEntries"`
	} `json:"limits"`
	Components map[string]struct {
		Props map[string]prop `json:"props"`
	} `json:"components"`
	Common struct {
		Props map[string]prop `json:"props"`
	} `json:"common"`
	Parts struct {
		MaxParts  int `json:"maxParts"`
		MaxParams int `json:"maxParams"`
		MaxBlocks int `json:"maxBlocks"`
	} `json:"parts"`
	Expands    map[string][]json.RawMessage `json:"expands"` // an old block and the blocks it now stands for
	DeckData   map[string]DeckValue         `json:"deckData"`
	Colors     []string                     `json:"colors"`
	Searchable map[string]string            `json:"searchable"`
	Icons      []string                     `json:"icons"` // SF Symbols the app can draw on every platform
	Links      struct {
		Targets []string `json:"targets"`
		Periods []string `json:"periods"`
	} `json:"links"`
}

// DeckValue is one deck value a spec can point to with {"$data": "deck.…"}. The app computes it.
type DeckValue struct {
	Kind        string   `json:"kind"`
	Fields      []string `json:"fields"`
	Description string   `json:"description"`
}

// propOf finds a component prop, then a prop every component takes (hideWhenEmpty, hideWhenData).
func propOf(typ, name string) (prop, bool) {
	if p, ok := cat.Components[typ].Props[name]; ok {
		return p, true
	}
	p, ok := cat.Common.Props[name]
	return p, ok
}

var cat = func() catalog {
	var c catalog
	if err := json.Unmarshal(Raw, &c); err != nil {
		panic("uicatalog: " + err.Error())
	}
	return c
}()

func MaxVisibleTabs() int { return cat.Limits.MaxVisibleTabs }
func MaxScreens() int     { return cat.Limits.MaxScreens }
func MaxDataBytes() int   { return cat.Limits.MaxDataBytes }
func MaxDataBundles() int { return cat.Limits.MaxDataBundles }

func DeckData() map[string]DeckValue { return cat.DeckData }

type Screen struct {
	Version int               `json:"version"`
	ID      string            `json:"id"`
	Title   string            `json:"title"`
	Icon    string            `json:"icon"`
	Blocks  []json.RawMessage `json:"blocks"`
	// Template is the app template the screen came from. Optional; KeepTemplate carries it to later versions.
	Template string `json:"template,omitempty"`
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
var httpsURL = regexp.MustCompile(`^(?i:https)://[^\s]+$`)

// Validate returns the parsed spec if it follows the catalog rules, else a reason the agent can fix.
func Validate(raw []byte) (Screen, error) {
	var s Screen
	if len(raw) > cat.Limits.MaxSpecBytes {
		return s, fmt.Errorf("설계도가 %d바이트를 넘는다", cat.Limits.MaxSpecBytes)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		return s, fmt.Errorf("JSON 객체가 아니다")
	}
	// encoding/json ignores key case, so keys are matched exactly by hand
	fields := map[string]any{"version": &s.Version, "id": &s.ID, "title": &s.Title, "icon": &s.Icon, "blocks": &s.Blocks, "template": &s.Template}
	for k := range top {
		if _, ok := fields[k]; !ok {
			return s, fmt.Errorf("설계도에 없는 속성 %q", k)
		}
	}
	for k, dst := range fields {
		v, ok := top[k]
		if (k == "icon" || k == "template") && (!ok || isNull(v)) {
			continue // icon: FitIcon fills it. template: optional
		}
		if !ok || isNull(v) {
			return s, fmt.Errorf("%s 가 필요하다", k)
		}
		if err := json.Unmarshal(v, dst); err != nil {
			return s, fmt.Errorf("%s 의 형식이 틀렸다", k)
		}
	}
	switch {
	case s.Version != 1:
		return s, fmt.Errorf("version 은 1 이어야 한다")
	case !idPattern.MatchString(s.ID):
		return s, fmt.Errorf("id 는 소문자, 숫자, - 로 32자 이하")
	case graphemeCount(s.Title) < 1 || graphemeCount(s.Title) > 20:
		return s, fmt.Errorf("title 은 1~20자")
	case !between(s.Icon, 0, 60):
		return s, fmt.Errorf("icon 은 SF Symbols 이름 60자 이하")
	case s.Template != "" && !idPattern.MatchString(s.Template):
		return s, fmt.Errorf("template 은 소문자, 숫자, - 로 32자 이하")
	case len(s.Blocks) == 0 || len(s.Blocks) > cat.Limits.MaxBlocks:
		return s, fmt.Errorf("blocks 는 1~%d개", cat.Limits.MaxBlocks)
	}
	for i, b := range s.Blocks {
		if err := validateBlock(b); err != nil {
			return s, fmt.Errorf("blocks[%d]: %w", i, err)
		}
	}
	if err := checkSearch(s.Blocks); err != nil {
		return s, withTopic(ComponentTopic("search"), err)
	}
	if err := checkNotes(s.Blocks); err != nil {
		return s, withTopic(TopicNotes, err)
	}
	if err := checkRefresh(s.Blocks); err != nil {
		return s, withTopic(TopicRefresh, err)
	}
	if err := checkPickCount(s.Blocks); err != nil {
		return s, withTopic(ComponentTopic("pick"), err)
	}
	return s, nil
}

var routineIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidBundleName is the form that screen ids and data bundle names follow.
func ValidBundleName(s string) bool { return idPattern.MatchString(s) }

// checkRefresh checks that refresh has one of say, routine, data, bundles, and that routine and data/bundles have the form of a routine id and bundle names.
func checkRefresh(blocks []json.RawMessage) error {
	for i, b := range blocks {
		var x struct {
			Type    string `json:"type"`
			Say     any    `json:"say"`
			Routine any    `json:"routine"`
			Data    any    `json:"data"`
			Bundles any    `json:"bundles"`
		}
		json.Unmarshal(b, &x)
		if x.Type != "refresh" {
			continue
		}
		say, _ := x.Say.(string)
		routine, rOK := x.Routine.(string)
		data, dOK := x.Data.(string)
		switch {
		case strings.TrimSpace(say) == "" && x.Routine == nil && x.Data == nil && x.Bundles == nil:
			return fmt.Errorf("blocks[%d]: refresh 는 say, routine, data, bundles 중 하나가 필요하다", i)
		case x.Routine != nil && (!rOK || !routineIDPattern.MatchString(routine)):
			return fmt.Errorf("blocks[%d]: refresh.routine 은 루틴 id(영문, 숫자, _, - 64자 이하)여야 한다", i)
		case x.Data != nil && (!dOK || !ValidBundleName(data)):
			return fmt.Errorf("blocks[%d]: refresh.data 는 묶음 이름(소문자, 숫자, - 32자 이하)이어야 한다", i)
		case x.Bundles != nil && !validBundleList(x.Bundles):
			return fmt.Errorf("blocks[%d]: refresh.bundles 는 묶음 이름 %d~%d개의 배열이어야 한다", i, cat.Components["refresh"].Props["bundles"].MinItems, cat.Components["refresh"].Props["bundles"].MaxItems)
		}
	}
	return nil
}

func validBundleList(v any) bool {
	list, ok := v.([]any)
	if p := cat.Components["refresh"].Props["bundles"]; !ok || len(list) < p.MinItems || len(list) > p.MaxItems {
		return false
	}
	for _, x := range list {
		s, ok := x.(string)
		if !ok || !ValidBundleName(s) {
			return false
		}
	}
	return true
}

// checkSearch checks that search's targets and fields are text arrays and that targets are titles of list parts on this screen.
func checkSearch(blocks []json.RawMessage) error {
	var titles []string
	for _, b := range blocks {
		var x struct {
			Type  string `json:"type"`
			Title string `json:"title"`
		}
		json.Unmarshal(b, &x)
		if _, ok := cat.Searchable[x.Type]; ok && x.Title != "" {
			titles = append(titles, x.Title)
		}
	}
	for i, b := range blocks {
		var x struct {
			Type    string          `json:"type"`
			Targets json.RawMessage `json:"targets"`
			Fields  json.RawMessage `json:"fields"`
		}
		json.Unmarshal(b, &x)
		if x.Type != "search" {
			continue
		}
		var targets, fields []string
		if x.Targets != nil && json.Unmarshal(x.Targets, &targets) != nil {
			return fmt.Errorf("blocks[%d]: search.targets 는 목록 부품 title 의 글 배열이어야 한다", i)
		}
		if x.Fields != nil && json.Unmarshal(x.Fields, &fields) != nil {
			return fmt.Errorf("blocks[%d]: search.fields 는 칸 이름 글 배열이어야 한다", i)
		}
		for _, t := range targets {
			if !slices.Contains(titles, t) {
				return fmt.Errorf("blocks[%d]: search.targets 의 %q 와 title 이 같은 목록 부품(%v)이 이 화면에 없다", i, t, searchableTypes())
			}
		}
	}
	return nil
}

func searchableTypes() []string {
	out := make([]string, 0, len(cat.Searchable))
	for k := range cat.Searchable {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

type Starter struct {
	ID  string
	Raw []byte
}

// Starters are the samples first put into a new agent. The order is the tab order.
// FirstTabs are the tabs a new agent starts with. Empty: it starts with home only and picks tabs via "customize my tabs".
func FirstTabs() []string { return []string{} }

func Starters() []Starter {
	mk := func(id, title, icon string) Starter {
		raw, _ := json.Marshal(map[string]any{"version": 1, "id": id, "title": title, "icon": icon, "blocks": []map[string]string{{"type": id}}})
		return Starter{id, raw}
	}
	return []Starter{mk("rooms", "방", "bubble.left"), mk("routines", "루틴", "repeat"), mk("costs", "비용", "chart.bar")}
}
