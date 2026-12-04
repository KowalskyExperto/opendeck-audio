package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"sync"
	"time"

	"github.com/kowalsky/opendeck-audio/internal/audio"
	"github.com/kowalsky/opendeck-audio/internal/icons"
	"github.com/kowalsky/opendeck-audio/internal/openaction"
	"github.com/kowalsky/opendeck-audio/internal/renderer"
	"github.com/kowalsky/opendeck-audio/internal/slots"
)

const (
	repeatInitialDelay = 360 * time.Millisecond
	repeatInterval     = 130 * time.Millisecond
	longPressThreshold = 600 * time.Millisecond
)

// ActionSettings stores per-key configuration managed via the Property Inspector.
type ActionSettings struct {
	Slot             int    `json:"slot"`             // 0 = Auto, 1..32 = pinned slot
	Step             int    `json:"step"`             // 0 = use global VolumeStep
	ShowAppInfo      *bool  `json:"showAppInfo"`      // default true for Vol +/-
	LongPress        string `json:"longPress"`        // "reset100" | "reset50" | "none"
	LongPressAction  string `json:"longPressAction"`  // legacy alias
	Target           string `json:"target"`           // "sink" | "source" (Master action)
	Mode             string `json:"mode"`             // "mute" | "up" | "down" (Master action)
	PageSizeOverride int    `json:"pageSizeOverride"` // 0 = auto
}

func (s ActionSettings) showAppInfo() bool {
	if s.ShowAppInfo == nil {
		return true
	}
	return *s.ShowAppInfo
}

func (s ActionSettings) longPressAction() string {
	val := s.LongPress
	if val == "" {
		val = s.LongPressAction
	}
	switch val {
	case "reset50", "none":
		return val
	default:
		return "reset100"
	}
}

func (s ActionSettings) masterIsSource() bool {
	return s.Target == "source"
}

func (s ActionSettings) masterMode() string {
	switch s.Mode {
	case "up", "down":
		return s.Mode
	default:
		return "mute"
	}
}

// KeyInstance tracks one active action placed on a Stream Deck key.
type KeyInstance struct {
	Context   string
	Action    string
	Row       int
	Column    int
	HasCoords bool
	Settings  ActionSettings
}

type pressHandle struct {
	cancel         context.CancelFunc
	longPressFired bool
}

// OpenActionTransport abstracts *openaction.Client for unit and integration testing.
type OpenActionTransport interface {
	ReadEvent() (openaction.IncomingEvent, error)
	InvalidateContext(context string)
	SetImage(context, imageDataURI string) error
	SetTitle(context, title string) error
	SetGlobalSettings(settings any) error
	SendToPropertyInspector(action, context string, payload any) error
	LogMessage(msg string)
	Close() error
}

// Runtime coordinates OpenDeck events, audio snapshots, dynamic slots, and rendering.
type Runtime struct {
	oa      OpenActionTransport
	backend audio.Backend
	slots   *slots.Manager
	icons   *icons.Resolver

	mu               sync.Mutex
	instances        map[string]*KeyInstance
	resolvedSlots    map[string]int
	inferredPageSize int
	openPI           map[string]string // context -> action UUID
	presses          map[string]*pressHandle
	graceTimer       *time.Timer
	rootCtx          context.Context
}

// New creates a new plugin Runtime.
func New(oa OpenActionTransport, backend audio.Backend, slotMgr *slots.Manager, iconResolver *icons.Resolver) *Runtime {
	if slotMgr == nil {
		slotMgr = slots.NewManager(slots.DefaultGlobalConfig(), nil)
	}
	if iconResolver == nil {
		iconResolver = icons.NewResolver()
	}
	return &Runtime{
		oa:            oa,
		backend:       backend,
		slots:         slotMgr,
		icons:         iconResolver,
		instances:     make(map[string]*KeyInstance),
		resolvedSlots: make(map[string]int),
		openPI:        make(map[string]string),
		presses:       make(map[string]*pressHandle),
	}
}

// Run starts watching audio events and processing OpenDeck WebSocket messages until ctx cancels or EOF.
func (r *Runtime) Run(ctx context.Context) error {
	r.mu.Lock()
	r.rootCtx = ctx
	r.mu.Unlock()

	defer r.cleanupTimers()

	// Initial audio snapshot before/alongside watch loop.
	go r.refreshAudio(ctx)

	// Start PipeWire / PulseAudio event monitor.
	go r.backend.Watch(ctx, func() {
		r.refreshAudio(ctx)
	})

	eventErrCh := make(chan error, 1)
	go func() {
		for {
			ev, err := r.oa.ReadEvent()
			if err != nil {
				eventErrCh <- err
				return
			}
			r.handleEvent(ev)
		}
	}()

	select {
	case <-ctx.Done():
		_ = r.oa.Close()
		return nil
	case err := <-eventErrCh:
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
}

func (r *Runtime) cleanupTimers() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.graceTimer != nil {
		r.graceTimer.Stop()
		r.graceTimer = nil
	}
	for ctxID, p := range r.presses {
		p.cancel()
		delete(r.presses, ctxID)
	}
}

func (r *Runtime) refreshAudio(ctx context.Context) {
	qCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	snap, err := r.backend.Snapshot(qCtx)
	if err != nil {
		log.Printf("[opendeck-audio] audio snapshot error: %v", err)
		return
	}

	nextExpiry := r.slots.UpdateSnapshot(snap)
	r.scheduleGrace(nextExpiry)
	r.renderAll()
	r.pushStatusToOpenPIs()
}

func (r *Runtime) scheduleGrace(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.graceTimer != nil {
		r.graceTimer.Stop()
		r.graceTimer = nil
	}
	if d <= 0 {
		return
	}
	// Add tiny 20ms cushion so monotonic clock comparisons always pass when timer fires.
	r.graceTimer = time.AfterFunc(d+20*time.Millisecond, func() {
		changed, next := r.slots.ReevaluateGrace()
		if next > 0 {
			r.scheduleGrace(next)
		}
		if changed {
			r.renderAll()
			r.pushStatusToOpenPIs()
		}
	})
}

func (r *Runtime) handleEvent(ev openaction.IncomingEvent) {
	switch ev.Event {
	case "willAppear":
		r.onWillAppear(ev)
	case "willDisappear":
		r.onWillDisappear(ev)
	case "didReceiveSettings":
		r.onDidReceiveSettings(ev)
	case "didReceiveGlobalSettings":
		r.onDidReceiveGlobalSettings(ev)
	case "keyDown":
		r.onKeyDown(ev)
	case "keyUp":
		r.onKeyUp(ev)
	case "propertyInspectorDidAppear":
		r.mu.Lock()
		r.openPI[ev.Context] = ev.Action
		r.mu.Unlock()
		r.sendStatusToPI(ev.Action, ev.Context)
	case "propertyInspectorDidDisappear":
		r.mu.Lock()
		delete(r.openPI, ev.Context)
		r.mu.Unlock()
	case "sendToPlugin":
		r.onSendToPlugin(ev)
	}
}

func (r *Runtime) onWillAppear(ev openaction.IncomingEvent) {
	var payload openaction.KeyPayload
	_ = json.Unmarshal(ev.Payload, &payload)

	var settings ActionSettings
	if len(payload.Settings) > 0 {
		_ = json.Unmarshal(payload.Settings, &settings)
	}

	inst := &KeyInstance{
		Context:  ev.Context,
		Action:   ev.Action,
		Settings: settings,
	}
	if payload.Coordinates != nil {
		inst.Row = payload.Coordinates.Row
		inst.Column = payload.Coordinates.Column
		inst.HasCoords = true
	}

	r.oa.InvalidateContext(ev.Context)

	r.mu.Lock()
	r.instances[ev.Context] = inst
	r.recomputeLayoutLocked()
	r.mu.Unlock()

	r.renderAll()
	r.pushStatusToOpenPIs()
}

func (r *Runtime) onWillDisappear(ev openaction.IncomingEvent) {
	r.oa.InvalidateContext(ev.Context)

	r.mu.Lock()
	if p, ok := r.presses[ev.Context]; ok {
		p.cancel()
		delete(r.presses, ev.Context)
	}
	delete(r.instances, ev.Context)
	delete(r.openPI, ev.Context)
	r.recomputeLayoutLocked()
	r.mu.Unlock()

	r.renderAll()
	r.pushStatusToOpenPIs()
}

func (r *Runtime) onDidReceiveSettings(ev openaction.IncomingEvent) {
	var payload openaction.KeyPayload
	_ = json.Unmarshal(ev.Payload, &payload)

	var settings ActionSettings
	if len(payload.Settings) > 0 {
		_ = json.Unmarshal(payload.Settings, &settings)
	}

	r.mu.Lock()
	inst, ok := r.instances[ev.Context]
	if !ok {
		inst = &KeyInstance{
			Context: ev.Context,
			Action:  ev.Action,
		}
		r.instances[ev.Context] = inst
	}
	inst.Settings = settings
	if payload.Coordinates != nil {
		inst.Row = payload.Coordinates.Row
		inst.Column = payload.Coordinates.Column
		inst.HasCoords = true
	}
	r.recomputeLayoutLocked()
	r.mu.Unlock()

	r.renderAll()
	r.pushStatusToOpenPIs()
}

func (r *Runtime) onDidReceiveGlobalSettings(ev openaction.IncomingEvent) {
	var payload openaction.GlobalSettingsPayload
	if err := json.Unmarshal(ev.Payload, &payload); err != nil {
		return
	}
	if len(payload.Settings) == 0 || string(payload.Settings) == "{}" || string(payload.Settings) == "null" {
		return
	}

	cfg := slots.DefaultGlobalConfig()
	if err := json.Unmarshal(payload.Settings, &cfg); err != nil {
		log.Printf("[opendeck-audio] invalid global settings: %v", err)
		return
	}
	nextExpiry := r.slots.SetConfig(cfg)
	r.scheduleGrace(nextExpiry)

	// Re-query audio immediately so toggling hideCorked/groupByApp/ignoredApps takes instant effect.
	r.mu.Lock()
	ctx := r.rootCtx
	r.mu.Unlock()
	if ctx != nil {
		go r.refreshAudio(ctx)
	} else {
		r.renderAll()
		r.pushStatusToOpenPIs()
	}
}

func (r *Runtime) onSendToPlugin(ev openaction.IncomingEvent) {
	var msg struct {
		Type     string              `json:"type"`
		Settings *slots.GlobalConfig `json:"settings,omitempty"`
	}
	if err := json.Unmarshal(ev.Payload, &msg); err != nil {
		return
	}
	switch msg.Type {
	case "requestState", "getStatus":
		r.sendStatusToPI(ev.Action, ev.Context)
	case "refreshAudio", "refresh":
		r.mu.Lock()
		ctx := r.rootCtx
		r.mu.Unlock()
		if ctx != nil {
			go r.refreshAudio(ctx)
		}
	case "updateGlobalSettings":
		if msg.Settings != nil {
			cfg := *msg.Settings
			cfg.Normalize()
			nextExpiry := r.slots.SetConfig(cfg)
			r.scheduleGrace(nextExpiry)
			_ = r.oa.SetGlobalSettings(cfg)

			r.mu.Lock()
			ctx := r.rootCtx
			r.mu.Unlock()
			if ctx != nil {
				go r.refreshAudio(ctx)
			} else {
				r.renderAll()
				r.pushStatusToOpenPIs()
			}
		}
	}
}

func (r *Runtime) recomputeLayoutLocked() {
	refs := make([]slots.KeyInstanceRef, 0, len(r.instances))
	pageOverride := 0

	for _, inst := range r.instances {
		if inst.Settings.PageSizeOverride > 0 {
			pageOverride = inst.Settings.PageSizeOverride
		}
		if slots.IsDynamicAppAction(inst.Action) {
			refs = append(refs, slots.KeyInstanceRef{
				Context:      inst.Context,
				Action:       inst.Action,
				ExplicitSlot: inst.Settings.Slot,
				Row:          inst.Row,
				Column:       inst.Column,
				HasCoords:    inst.HasCoords,
			})
		}
	}

	resolved, inferredPageSize := slots.ResolveInstanceSlots(refs)
	r.resolvedSlots = resolved
	r.inferredPageSize = inferredPageSize

	if pageOverride > 0 {
		r.slots.SetPageSize(pageOverride)
	} else {
		r.slots.SetPageSize(inferredPageSize)
	}
}

func (r *Runtime) onKeyDown(ev openaction.IncomingEvent) {
	r.mu.Lock()
	inst, ok := r.instances[ev.Context]
	if !ok {
		r.mu.Unlock()
		return
	}
	instCopy := *inst
	slotNum := r.resolvedSlots[ev.Context]
	rootCtx := r.rootCtx
	if rootCtx == nil {
		rootCtx = context.Background()
	}

	// Cancel any stale press timer for this key.
	if prev, exists := r.presses[ev.Context]; exists {
		prev.cancel()
		delete(r.presses, ev.Context)
	}
	r.mu.Unlock()

	switch instCopy.Action {
	case slots.ActionPagePrev:
		if r.slots.PrevPage() {
			r.renderAll()
			r.pushStatusToOpenPIs()
		}
	case slots.ActionPageNext:
		if r.slots.NextPage() {
			r.renderAll()
			r.pushStatusToOpenPIs()
		}
	case slots.ActionAppVolUp:
		r.startRepeatingPress(rootCtx, ev.Context, func() {
			r.stepAppVolume(rootCtx, slotNum, +r.effectiveStep(instCopy.Settings))
		})
	case slots.ActionAppVolDown:
		r.startRepeatingPress(rootCtx, ev.Context, func() {
			r.stepAppVolume(rootCtx, slotNum, -r.effectiveStep(instCopy.Settings))
		})
	case slots.ActionAppMute:
		r.startLongPressCapable(rootCtx, ev.Context, func() {
			r.handleAppLongPress(rootCtx, slotNum, instCopy.Settings.longPressAction())
		})
	case slots.ActionMaster:
		switch instCopy.Settings.masterMode() {
		case "up":
			r.startRepeatingPress(rootCtx, ev.Context, func() {
				r.stepMasterVolume(rootCtx, instCopy.Settings.masterIsSource(), +r.effectiveStep(instCopy.Settings))
			})
		case "down":
			r.startRepeatingPress(rootCtx, ev.Context, func() {
				r.stepMasterVolume(rootCtx, instCopy.Settings.masterIsSource(), -r.effectiveStep(instCopy.Settings))
			})
		default:
			r.startLongPressCapable(rootCtx, ev.Context, func() {
				r.handleMasterLongPress(rootCtx, instCopy.Settings.masterIsSource(), instCopy.Settings.longPressAction())
			})
		}
	}
}

func (r *Runtime) onKeyUp(ev openaction.IncomingEvent) {
	r.mu.Lock()
	inst, hasInst := r.instances[ev.Context]
	var instCopy KeyInstance
	if hasInst {
		instCopy = *inst
	}
	slotNum := r.resolvedSlots[ev.Context]
	rootCtx := r.rootCtx
	if rootCtx == nil {
		rootCtx = context.Background()
	}

	longFired := false
	if p, ok := r.presses[ev.Context]; ok {
		longFired = p.longPressFired
		p.cancel()
		delete(r.presses, ev.Context)
	}
	r.mu.Unlock()

	if !hasInst || longFired {
		return
	}

	switch instCopy.Action {
	case slots.ActionAppMute:
		r.toggleAppMute(rootCtx, slotNum)
	case slots.ActionMaster:
		if instCopy.Settings.masterMode() == "mute" {
			r.toggleMasterMute(rootCtx, instCopy.Settings.masterIsSource())
		}
	}
}

func (r *Runtime) startRepeatingPress(parent context.Context, ctxID string, actionFn func()) {
	actionFn()

	pressCtx, cancel := context.WithCancel(parent)
	handle := &pressHandle{cancel: cancel}
	r.mu.Lock()
	r.presses[ctxID] = handle
	r.mu.Unlock()

	go func() {
		delay := time.NewTimer(repeatInitialDelay)
		defer delay.Stop()
		select {
		case <-pressCtx.Done():
			return
		case <-delay.C:
		}

		ticker := time.NewTicker(repeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-pressCtx.Done():
				return
			case <-ticker.C:
				actionFn()
			}
		}
	}()
}

func (r *Runtime) startLongPressCapable(parent context.Context, ctxID string, longFn func()) {
	pressCtx, cancel := context.WithCancel(parent)
	handle := &pressHandle{cancel: cancel}
	r.mu.Lock()
	r.presses[ctxID] = handle
	r.mu.Unlock()

	go func() {
		t := time.NewTimer(longPressThreshold)
		defer t.Stop()
		select {
		case <-pressCtx.Done():
			return
		case <-t.C:
			r.mu.Lock()
			if cur, ok := r.presses[ctxID]; ok && cur == handle {
				cur.longPressFired = true
			}
			r.mu.Unlock()
			longFn()
		}
	}()
}

func (r *Runtime) effectiveStep(s ActionSettings) int {
	if s.Step >= 1 && s.Step <= 50 {
		return s.Step
	}
	return r.slots.Config().VolumeStep
}

func (r *Runtime) stepAppVolume(ctx context.Context, slotNum int, delta int) {
	app, ok := r.slots.AppForSlot(slotNum)
	if !ok {
		return
	}
	maxVol := r.slots.Config().MaxVolume
	newVol := clamp(app.Volume+delta, 0, maxVol)
	if newVol == app.Volume && !app.Muted {
		return
	}

	r.slots.ApplyOptimisticVolume(app.Key, newVol)
	if app.Muted && delta > 0 {
		r.slots.ApplyOptimisticMute(app.Key, false)
	}
	r.renderAll()

	go func(ids []int, vol int, unmute bool) {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if unmute {
			_ = r.backend.SetStreamMute(c, ids, false)
		}
		if err := r.backend.SetStreamVolume(c, ids, vol); err != nil {
			log.Printf("[opendeck-audio] set stream volume error: %v", err)
		}
	}(app.StreamIDs, newVol, app.Muted && delta > 0)
}

func (r *Runtime) toggleAppMute(ctx context.Context, slotNum int) {
	app, ok := r.slots.AppForSlot(slotNum)
	if !ok {
		return
	}
	nextMute := !app.Muted
	r.slots.ApplyOptimisticMute(app.Key, nextMute)
	r.renderAll()

	go func(ids []int, muted bool) {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := r.backend.SetStreamMute(c, ids, muted); err != nil {
			log.Printf("[opendeck-audio] set stream mute error: %v", err)
		}
	}(app.StreamIDs, nextMute)
}

func (r *Runtime) handleAppLongPress(ctx context.Context, slotNum int, action string) {
	if action == "none" {
		return
	}
	app, ok := r.slots.AppForSlot(slotNum)
	if !ok {
		return
	}
	targetVol := 100
	if action == "reset50" {
		targetVol = 50
	}
	targetVol = clamp(targetVol, 0, r.slots.Config().MaxVolume)

	r.slots.ApplyOptimisticVolume(app.Key, targetVol)
	r.slots.ApplyOptimisticMute(app.Key, false)
	r.renderAll()

	go func(ids []int, vol int) {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = r.backend.SetStreamMute(c, ids, false)
		_ = r.backend.SetStreamVolume(c, ids, vol)
	}(app.StreamIDs, targetVol)
}

func (r *Runtime) stepMasterVolume(ctx context.Context, isSource bool, delta int) {
	master := r.slots.MasterState()
	ch := master.Sink
	if isSource {
		ch = master.Source
	}
	if !ch.Available {
		return
	}
	maxVol := r.slots.Config().MaxVolume
	newVol := clamp(ch.Volume+delta, 0, maxVol)
	nextMuted := ch.Muted
	if ch.Muted && delta > 0 {
		nextMuted = false
	}

	r.slots.ApplyOptimisticMaster(isSource, newVol, nextMuted)
	r.renderAll()

	go func() {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if ch.Muted && delta > 0 {
			_ = r.backend.SetMasterMute(c, isSource, false)
		}
		if err := r.backend.SetMasterVolume(c, isSource, newVol); err != nil {
			log.Printf("[opendeck-audio] set master volume error: %v", err)
		}
	}()
}

func (r *Runtime) toggleMasterMute(ctx context.Context, isSource bool) {
	master := r.slots.MasterState()
	ch := master.Sink
	if isSource {
		ch = master.Source
	}
	if !ch.Available {
		return
	}
	nextMuted := !ch.Muted
	r.slots.ApplyOptimisticMaster(isSource, ch.Volume, nextMuted)
	r.renderAll()

	go func() {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := r.backend.SetMasterMute(c, isSource, nextMuted); err != nil {
			log.Printf("[opendeck-audio] set master mute error: %v", err)
		}
	}()
}

func (r *Runtime) handleMasterLongPress(ctx context.Context, isSource bool, action string) {
	if action == "none" {
		return
	}
	master := r.slots.MasterState()
	ch := master.Sink
	if isSource {
		ch = master.Source
	}
	if !ch.Available {
		return
	}
	targetVol := 100
	if action == "reset50" {
		targetVol = 50
	}
	targetVol = clamp(targetVol, 0, r.slots.Config().MaxVolume)

	r.slots.ApplyOptimisticMaster(isSource, targetVol, false)
	r.renderAll()

	go func() {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_ = r.backend.SetMasterMute(c, isSource, false)
		_ = r.backend.SetMasterVolume(c, isSource, targetVol)
	}()
}

func (r *Runtime) renderAll() {
	r.mu.Lock()
	instances := make([]KeyInstance, 0, len(r.instances))
	resolved := make(map[string]int, len(r.resolvedSlots))
	for k, v := range r.resolvedSlots {
		resolved[k] = v
	}
	for _, inst := range r.instances {
		instances = append(instances, *inst)
	}
	r.mu.Unlock()

	cfg := r.slots.Config()
	curPage, totalPages, appCount := r.slots.PageInfo()
	master := r.slots.MasterState()

	for _, inst := range instances {
		var img string
		switch inst.Action {
		case slots.ActionAppMute:
			slotNum := resolved[inst.Context]
			if app, ok := r.slots.AppForSlot(slotNum); ok {
				iconURI := r.icons.Resolve(app.IconName, app.Binary, app.DisplayName)
				img = renderer.RenderAppMute(*app, iconURI, cfg.MaxVolume)
			} else {
				img = renderer.RenderEmpty(cfg.EmptyStyle, slotNum)
			}
		case slots.ActionAppVolUp:
			slotNum := resolved[inst.Context]
			if app, ok := r.slots.AppForSlot(slotNum); ok {
				img = renderer.RenderAppVolButton(*app, true, inst.Settings.showAppInfo(), cfg.MaxVolume)
			} else {
				img = renderer.RenderEmpty(cfg.EmptyStyle, slotNum)
			}
		case slots.ActionAppVolDown:
			slotNum := resolved[inst.Context]
			if app, ok := r.slots.AppForSlot(slotNum); ok {
				img = renderer.RenderAppVolButton(*app, false, inst.Settings.showAppInfo(), cfg.MaxVolume)
			} else {
				img = renderer.RenderEmpty(cfg.EmptyStyle, slotNum)
			}
		case slots.ActionPagePrev:
			img = renderer.RenderPageButton(false, curPage, totalPages, appCount)
		case slots.ActionPageNext:
			img = renderer.RenderPageButton(true, curPage, totalPages, appCount)
		case slots.ActionMaster:
			isSource := inst.Settings.masterIsSource()
			ch := master.Sink
			if isSource {
				ch = master.Source
			}
			img = renderer.RenderMaster(ch, isSource, inst.Settings.masterMode(), cfg.MaxVolume)
		default:
			continue
		}

		_ = r.oa.SetTitle(inst.Context, "")
		_ = r.oa.SetImage(inst.Context, img)
	}
}

func (r *Runtime) pushStatusToOpenPIs() {
	r.mu.Lock()
	targets := make(map[string]string, len(r.openPI))
	for ctxID, action := range r.openPI {
		targets[ctxID] = action
	}
	r.mu.Unlock()

	for ctxID, action := range targets {
		r.sendStatusToPI(action, ctxID)
	}
}

func (r *Runtime) sendStatusToPI(action, ctxID string) {
	r.mu.Lock()
	resolvedSlot := r.resolvedSlots[ctxID]
	inferredSize := r.inferredPageSize
	r.mu.Unlock()
	if inferredSize < 1 {
		inferredSize = 1
	}

	curPage, totalPages, _ := r.slots.PageInfo()
	apps := r.slots.VisibleApps()
	type piApp struct {
		Slot        int    `json:"slot"`
		Key         string `json:"key"`
		DisplayName string `json:"displayName"`
		Volume      int    `json:"volume"`
		Muted       bool   `json:"muted"`
		InGrace     bool   `json:"inGrace"`
		Streams     int    `json:"streams"`
	}
	list := make([]piApp, 0, len(apps))
	for i, a := range apps {
		list = append(list, piApp{
			Slot:        i + 1,
			Key:         a.Key,
			DisplayName: a.DisplayName,
			Volume:      a.Volume,
			Muted:       a.Muted,
			InGrace:     a.InGrace,
			Streams:     len(a.StreamIDs),
		})
	}

	_ = r.oa.SendToPropertyInspector(action, ctxID, map[string]any{
		"type":             "state",
		"resolvedSlot":     resolvedSlot,
		"inferredPageSize": inferredSize,
		"currentPage":      curPage,
		"totalPages":       totalPages,
		"apps":             list,
		"globalSettings":   r.slots.Config(),
	})
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
