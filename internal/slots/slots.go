package slots

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kowalsky/opendeck-audio/internal/audio"
)

// Action UUID constants shared across the plugin.
const (
	ActionAppMute    = "com.kowalsky.opendeck-audio.app-mute"
	ActionAppVolUp   = "com.kowalsky.opendeck-audio.app-vol-up"
	ActionAppVolDown = "com.kowalsky.opendeck-audio.app-vol-down"
	ActionPagePrev   = "com.kowalsky.opendeck-audio.page-prev"
	ActionPageNext   = "com.kowalsky.opendeck-audio.page-next"
	ActionMaster     = "com.kowalsky.opendeck-audio.master"
)

// DefaultIgnoredApps filters noisy desktop/system audio clients from occupying mixer slots.
var DefaultIgnoredApps = []string{
	"speech-dispatcher",
	"speech-dispatcher-dummy",
	"canberra-gtk-play",
	"libcanberra",
	"gsd-media-keys",
	"org.kde.plasma.notifications",
	"knotify",
	"dunst",
	"mako",
}

// GlobalConfig stores plugin-wide settings synced via OpenDeck globalSettings.
type GlobalConfig struct {
	HideCorked        bool     `json:"hideCorked"`
	DisappearDelaySec float64  `json:"disappearDelaySec"`
	GroupByApp        bool     `json:"groupByApp"`
	SortMode          string   `json:"sortMode"` // "appearance" | "name"
	MaxVolume         int      `json:"maxVolume"`
	VolumeStep        int      `json:"volumeStep"`
	EmptyStyle        string   `json:"emptyStyle"` // "blank" | "dim"
	IgnoredApps       []string `json:"ignoredApps"`
}

// DefaultGlobalConfig returns recommended defaults for dynamic audio mixing on Arch Linux.
func DefaultGlobalConfig() GlobalConfig {
	ignored := make([]string, len(DefaultIgnoredApps))
	copy(ignored, DefaultIgnoredApps)
	return GlobalConfig{
		HideCorked:        true,
		DisappearDelaySec: 3,
		GroupByApp:        true,
		SortMode:          "appearance",
		MaxVolume:         150,
		VolumeStep:        5,
		EmptyStyle:        "blank",
		IgnoredApps:       ignored,
	}
}

// Normalize clamps and fills missing fields in GlobalConfig.
func (c *GlobalConfig) Normalize() {
	if c.DisappearDelaySec < 0 {
		c.DisappearDelaySec = 0
	}
	if c.DisappearDelaySec > 300 {
		c.DisappearDelaySec = 300
	}
	if c.SortMode != "appearance" && c.SortMode != "name" {
		c.SortMode = "appearance"
	}
	if c.MaxVolume < 50 {
		c.MaxVolume = 100
	}
	if c.MaxVolume > 200 {
		c.MaxVolume = 200
	}
	if c.VolumeStep < 1 {
		c.VolumeStep = 5
	}
	if c.VolumeStep > 50 {
		c.VolumeStep = 50
	}
	if c.EmptyStyle != "blank" && c.EmptyStyle != "dim" {
		c.EmptyStyle = "blank"
	}
	if c.IgnoredApps == nil {
		c.IgnoredApps = append([]string(nil), DefaultIgnoredApps...)
	}
}

// AppEntry represents one dynamically assigned mixer slot entry (1 app or 1 stream).
type AppEntry struct {
	Key          string `json:"key"`
	DisplayName  string `json:"displayName"`
	Binary       string `json:"binary"`
	IconName     string `json:"iconName"`
	StreamIDs    []int  `json:"streamIds"`
	Volume       int    `json:"volume"`
	Muted        bool   `json:"muted"`
	InGrace      bool   `json:"inGrace"`
	FirstSeenAt  time.Time
	FirstSeenSeq uint64
	LastActive   time.Time
}

// KeyInstanceRef describes a visible key placed on a Stream Deck surface.
type KeyInstanceRef struct {
	Context      string
	Action       string
	ExplicitSlot int // 0 = Auto, >= 1 = pinned 1-based slot
	Row          int
	Column       int
	HasCoords    bool
}

// Manager maintains active audio apps, grace-period lifecycles, and pagination.
type Manager struct {
	mu           sync.RWMutex
	cfg          GlobalConfig
	nowFn        func() time.Time
	nextSeq      uint64
	entries      map[string]*AppEntry
	visibleOrder []AppEntry
	master       audio.MasterState
	currentPage  int
	pageSize     int
}

// NewManager constructs a SlotManager with optional custom clock for testing.
func NewManager(cfg GlobalConfig, nowFn func() time.Time) *Manager {
	cfg.Normalize()
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Manager{
		cfg:      cfg,
		nowFn:    nowFn,
		entries:  make(map[string]*AppEntry),
		pageSize: 8, // Sensible Stream Deck XL default (8 columns) until keys appear
	}
}

// Config returns a copy of the active global configuration.
func (m *Manager) Config() GlobalConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := m.cfg
	cp.IgnoredApps = append([]string(nil), m.cfg.IgnoredApps...)
	return cp
}

// SetConfig updates global configuration and recomputes visible entries.
func (m *Manager) SetConfig(cfg GlobalConfig) (nextExpiry time.Duration) {
	cfg.Normalize()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cfg
	return m.recomputeLocked(m.nowFn())
}

// UpdateSnapshot ingests a fresh PipeWire/PulseAudio snapshot and returns the shortest
// duration until a grace-period entry should be re-evaluated (0 if none pending).
func (m *Manager) UpdateSnapshot(snap audio.Snapshot) (nextExpiry time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.nowFn()
	m.master = snap.Master

	ignored := m.ignoredSetLocked()
	activeByKey := make(map[string]*AppEntry)
	volSums := make(map[string]int)
	volCounts := make(map[string]int)

	for _, st := range snap.Streams {
		if m.isIgnoredLocked(st, ignored) {
			continue
		}
		if m.cfg.HideCorked && st.Corked {
			continue
		}

		key := st.AppKey
		if !m.cfg.GroupByApp {
			key = fmt.Sprintf("%s#%d", st.AppKey, st.ID)
		}

		existing, ok := activeByKey[key]
		if !ok {
			firstSeen := now
			var seq uint64
			if prev, hadPrev := m.entries[key]; hadPrev {
				firstSeen = prev.FirstSeenAt
				seq = prev.FirstSeenSeq
			} else {
				m.nextSeq++
				seq = m.nextSeq
			}
			activeByKey[key] = &AppEntry{
				Key:          key,
				DisplayName:  st.DisplayName,
				Binary:       st.Binary,
				IconName:     st.IconName,
				StreamIDs:    []int{st.ID},
				Volume:       st.Volume,
				Muted:        st.Muted,
				InGrace:      false,
				FirstSeenAt:  firstSeen,
				FirstSeenSeq: seq,
				LastActive:   now,
			}
			volSums[key] = st.Volume
			volCounts[key] = 1
		} else {
			existing.StreamIDs = append(existing.StreamIDs, st.ID)
			if existing.IconName == "" && st.IconName != "" {
				existing.IconName = st.IconName
			}
			if existing.Binary == "" && st.Binary != "" {
				existing.Binary = st.Binary
			}
			// Grouped app is considered muted only if ALL its active streams are muted.
			existing.Muted = existing.Muted && st.Muted
			volSums[key] += st.Volume
			volCounts[key]++
		}
	}

	for key, entry := range activeByKey {
		sort.Ints(entry.StreamIDs)
		if cnt := volCounts[key]; cnt > 1 {
			entry.Volume = int(math.Round(float64(volSums[key]) / float64(cnt)))
		}
		m.entries[key] = entry
	}

	// Mark missing/inactive entries as in-grace (they will be purged in recomputeLocked if expired).
	for key, prev := range m.entries {
		if _, stillActive := activeByKey[key]; !stillActive {
			prev.InGrace = true
		}
	}

	return m.recomputeLocked(now)
}

// ReevaluateGrace removes entries whose disappear delay has elapsed.
// Returns (changed, nextExpiry).
func (m *Manager) ReevaluateGrace() (bool, time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	beforeCount := len(m.visibleOrder)
	nextExpiry := m.recomputeLocked(m.nowFn())
	return len(m.visibleOrder) != beforeCount, nextExpiry
}

func (m *Manager) recomputeLocked(now time.Time) time.Duration {
	graceDur := time.Duration(m.cfg.DisappearDelaySec * float64(time.Second))
	ignored := m.ignoredSetLocked()

	var minRemaining time.Duration
	visible := make([]AppEntry, 0, len(m.entries))

	for key, entry := range m.entries {
		if m.isEntryIgnoredLocked(entry, ignored) {
			delete(m.entries, key)
			continue
		}
		if entry.InGrace {
			elapsed := now.Sub(entry.LastActive)
			if graceDur <= 0 || elapsed >= graceDur {
				delete(m.entries, key)
				continue
			}
			remaining := graceDur - elapsed
			if minRemaining == 0 || remaining < minRemaining {
				minRemaining = remaining
			}
		}
		cp := *entry
		cp.StreamIDs = append([]int(nil), entry.StreamIDs...)
		visible = append(visible, cp)
	}

	sort.Slice(visible, func(i, j int) bool {
		if m.cfg.SortMode == "name" {
			li := strings.ToLower(visible[i].DisplayName)
			lj := strings.ToLower(visible[j].DisplayName)
			if li != lj {
				return li < lj
			}
			return visible[i].Key < visible[j].Key
		}
		// Default: stable order of first appearance.
		if !visible[i].FirstSeenAt.Equal(visible[j].FirstSeenAt) {
			return visible[i].FirstSeenAt.Before(visible[j].FirstSeenAt)
		}
		if visible[i].FirstSeenSeq != visible[j].FirstSeenSeq {
			return visible[i].FirstSeenSeq < visible[j].FirstSeenSeq
		}
		return visible[i].Key < visible[j].Key
	})

	m.visibleOrder = visible
	m.clampPageLocked()
	return minRemaining
}

func (m *Manager) ignoredSetLocked() map[string]bool {
	set := make(map[string]bool, len(m.cfg.IgnoredApps))
	for _, raw := range m.cfg.IgnoredApps {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s != "" {
			set[s] = true
		}
	}
	return set
}

func (m *Manager) isIgnoredLocked(st audio.Stream, ignored map[string]bool) bool {
	if len(ignored) == 0 {
		return false
	}
	candidates := []string{
		strings.ToLower(st.AppKey),
		strings.ToLower(st.DisplayName),
		strings.ToLower(st.RawName),
		strings.ToLower(st.Binary),
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if ignored[c] {
			return true
		}
		for pattern := range ignored {
			if strings.Contains(c, pattern) {
				return true
			}
		}
	}
	return false
}

func (m *Manager) isEntryIgnoredLocked(e *AppEntry, ignored map[string]bool) bool {
	if len(ignored) == 0 {
		return false
	}
	for _, c := range []string{strings.ToLower(e.Key), strings.ToLower(e.DisplayName), strings.ToLower(e.Binary)} {
		if c == "" {
			continue
		}
		if ignored[c] {
			return true
		}
	}
	return false
}

// SetPageSize updates how many dynamic slots fit on one page.
func (m *Manager) SetPageSize(size int) {
	if size < 1 {
		size = 1
	}
	m.mu.Lock()
	m.pageSize = size
	m.clampPageLocked()
	m.mu.Unlock()
}

func (m *Manager) clampPageLocked() {
	totalPages := m.totalPagesLocked()
	if m.currentPage >= totalPages {
		m.currentPage = totalPages - 1
	}
	if m.currentPage < 0 {
		m.currentPage = 0
	}
}

func (m *Manager) totalPagesLocked() int {
	if m.pageSize < 1 {
		return 1
	}
	if len(m.visibleOrder) == 0 {
		return 1
	}
	return (len(m.visibleOrder) + m.pageSize - 1) / m.pageSize
}

// PageInfo returns (currentPageOneBased, totalPages, totalActiveApps).
func (m *Manager) PageInfo() (current int, total int, appCount int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.currentPage + 1, m.totalPagesLocked(), len(m.visibleOrder)
}

// NextPage advances the active page if possible and returns true if changed.
func (m *Manager) NextPage() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.currentPage+1 < m.totalPagesLocked() {
		m.currentPage++
		return true
	}
	return false
}

// PrevPage moves to the previous page if possible and returns true if changed.
func (m *Manager) PrevPage() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.currentPage > 0 {
		m.currentPage--
		return true
	}
	return false
}

// AppForSlot returns the AppEntry currently assigned to 1-based slotNumber on the current page.
func (m *Manager) AppForSlot(slotNumber int) (*AppEntry, bool) {
	if slotNumber < 1 {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	idx := m.currentPage*m.pageSize + (slotNumber - 1)
	if idx < 0 || idx >= len(m.visibleOrder) {
		return nil, false
	}
	cp := m.visibleOrder[idx]
	cp.StreamIDs = append([]int(nil), cp.StreamIDs...)
	return &cp, true
}

// VisibleApps returns a snapshot copy of all currently visible apps in slot order.
func (m *Manager) VisibleApps() []AppEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]AppEntry, len(m.visibleOrder))
	for i, e := range m.visibleOrder {
		e.StreamIDs = append([]int(nil), e.StreamIDs...)
		out[i] = e
	}
	return out
}

// MasterState returns the latest system default sink and microphone state.
func (m *Manager) MasterState() audio.MasterState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.master
}

// ApplyOptimisticVolume updates an app's volume in memory immediately for lag-free button redraws.
func (m *Manager) ApplyOptimisticVolume(appKey string, newVolume int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[appKey]; ok {
		e.Volume = newVolume
	}
	for i := range m.visibleOrder {
		if m.visibleOrder[i].Key == appKey {
			m.visibleOrder[i].Volume = newVolume
		}
	}
}

// ApplyOptimisticMute updates an app's mute state in memory immediately.
func (m *Manager) ApplyOptimisticMute(appKey string, muted bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[appKey]; ok {
		e.Muted = muted
	}
	for i := range m.visibleOrder {
		if m.visibleOrder[i].Key == appKey {
			m.visibleOrder[i].Muted = muted
		}
	}
}

// ApplyOptimisticMaster updates system master sink/source state in memory immediately.
func (m *Manager) ApplyOptimisticMaster(isSource bool, volume int, muted bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if isSource {
		m.master.Source.Volume = volume
		m.master.Source.Muted = muted
	} else {
		m.master.Sink.Volume = volume
		m.master.Sink.Muted = muted
	}
}

// ResolveInstanceSlots assigns 1-based slot numbers to all dynamic app key instances.
// Each action type (Mute, Vol+, Vol-) resolves Auto slots independently in (row, column)
// reading order, so vertical 3-key channel strips, 2-key grids, and horizontal strips
// all align automatically without manual numbering.
// Returns (context -> 1-based slot, inferredPageSize).
func ResolveInstanceSlots(instances []KeyInstanceRef) (map[string]int, int) {
	byAction := make(map[string][]KeyInstanceRef)
	for _, inst := range instances {
		if !IsDynamicAppAction(inst.Action) {
			continue
		}
		byAction[inst.Action] = append(byAction[inst.Action], inst)
	}

	resolved := make(map[string]int, len(instances))
	maxSlot := 0

	for _, group := range byAction {
		used := make(map[int]bool)
		var autoList []KeyInstanceRef

		for _, inst := range group {
			if inst.ExplicitSlot >= 1 {
				resolved[inst.Context] = inst.ExplicitSlot
				used[inst.ExplicitSlot] = true
				if inst.ExplicitSlot > maxSlot {
					maxSlot = inst.ExplicitSlot
				}
			} else {
				autoList = append(autoList, inst)
			}
		}

		sort.Slice(autoList, func(i, j int) bool {
			if autoList[i].HasCoords != autoList[j].HasCoords {
				return autoList[i].HasCoords
			}
			if autoList[i].Row != autoList[j].Row {
				return autoList[i].Row < autoList[j].Row
			}
			if autoList[i].Column != autoList[j].Column {
				return autoList[i].Column < autoList[j].Column
			}
			return autoList[i].Context < autoList[j].Context
		})

		nextSlot := 1
		for _, inst := range autoList {
			for used[nextSlot] {
				nextSlot++
			}
			resolved[inst.Context] = nextSlot
			used[nextSlot] = true
			if nextSlot > maxSlot {
				maxSlot = nextSlot
			}
			nextSlot++
		}
	}

	if maxSlot < 1 {
		maxSlot = 1
	}
	return resolved, maxSlot
}

// IsDynamicAppAction returns true for actions bound to a dynamic application slot.
func IsDynamicAppAction(action string) bool {
	return action == ActionAppMute || action == ActionAppVolUp || action == ActionAppVolDown
}
