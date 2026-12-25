package tui

import (
	"charm.land/lipgloss/v2"

	"phpgo/complete"
	"phpgo/highlight"
	"phpgo/runner"
)

type completionKind = complete.Kind

const (
	compModel      = complete.KindModel
	compController = complete.KindController
	compRequest    = complete.KindRequest
	compResource   = complete.KindResource
	compService    = complete.KindService
	compJob        = complete.KindJob
	compEvent      = complete.KindEvent
	compListener   = complete.KindListener
	compPolicy     = complete.KindPolicy
	compMail       = complete.KindMail
	compNotify     = complete.KindNotify
	compCommand    = complete.KindCommand
	compMiddleware = complete.KindMiddleware
	compRule       = complete.KindRule
	compProvider   = complete.KindProvider
	compFacade     = complete.KindFacade
	compClass      = complete.KindClass
	compInterface  = complete.KindInterface
	compTrait      = complete.KindTrait
	compEnum       = complete.KindEnum
	compNamespace  = complete.KindNamespace
	compMethod     = complete.KindMethod
	compFunction   = complete.KindFunction
	compVariable   = complete.KindVariable
	compConstant   = complete.KindConstant
	compProperty   = complete.KindProperty
	compKeyword    = complete.KindKeyword
	compType       = complete.KindType
)

type compKindMeta struct {
	badge string
	style lipgloss.Style
}

var compKindStyles = [...]compKindMeta{
	compModel:      {badge: complete.KindBadge(compModel), style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))},
	compController: {badge: complete.KindBadge(compController), style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("51"))},
	compRequest:    {badge: complete.KindBadge(compRequest), style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))},
	compResource:   {badge: complete.KindBadge(compResource), style: lipgloss.NewStyle().Foreground(lipgloss.Color("75"))},
	compService:    {badge: complete.KindBadge(compService), style: lipgloss.NewStyle().Foreground(lipgloss.Color("141"))},
	compJob:        {badge: complete.KindBadge(compJob), style: lipgloss.NewStyle().Foreground(lipgloss.Color("215"))},
	compEvent:      {badge: complete.KindBadge(compEvent), style: lipgloss.NewStyle().Foreground(lipgloss.Color("213"))},
	compListener:   {badge: complete.KindBadge(compListener), style: lipgloss.NewStyle().Foreground(lipgloss.Color("213"))},
	compPolicy:     {badge: complete.KindBadge(compPolicy), style: lipgloss.NewStyle().Foreground(lipgloss.Color("179"))},
	compMail:       {badge: complete.KindBadge(compMail), style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compNotify:     {badge: complete.KindBadge(compNotify), style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compCommand:    {badge: complete.KindBadge(compCommand), style: lipgloss.NewStyle().Foreground(lipgloss.Color("114"))},
	compMiddleware: {badge: complete.KindBadge(compMiddleware), style: lipgloss.NewStyle().Foreground(lipgloss.Color("180"))},
	compRule:       {badge: complete.KindBadge(compRule), style: lipgloss.NewStyle().Foreground(lipgloss.Color("214"))},
	compProvider:   {badge: complete.KindBadge(compProvider), style: lipgloss.NewStyle().Foreground(lipgloss.Color("244"))},
	compFacade:     {badge: complete.KindBadge(compFacade), style: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))},
	compClass:      {badge: complete.KindBadge(compClass), style: lipgloss.NewStyle().Foreground(lipgloss.Color("80"))},
	compInterface:  {badge: complete.KindBadge(compInterface), style: lipgloss.NewStyle().Foreground(lipgloss.Color("80"))},
	compTrait:      {badge: complete.KindBadge(compTrait), style: lipgloss.NewStyle().Foreground(lipgloss.Color("80"))},
	compEnum:       {badge: complete.KindBadge(compEnum), style: lipgloss.NewStyle().Foreground(lipgloss.Color("81"))},
	compNamespace:  {badge: complete.KindBadge(compNamespace), style: lipgloss.NewStyle().Foreground(lipgloss.Color("245"))},
	compMethod:     {badge: complete.KindBadge(compMethod), style: lipgloss.NewStyle().Foreground(lipgloss.Color("221"))},
	compFunction:   {badge: complete.KindBadge(compFunction), style: lipgloss.NewStyle().Foreground(lipgloss.Color("221"))},
	compVariable:   {badge: complete.KindBadge(compVariable), style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compConstant:   {badge: complete.KindBadge(compConstant), style: lipgloss.NewStyle().Foreground(lipgloss.Color("81"))},
	compProperty:   {badge: complete.KindBadge(compProperty), style: lipgloss.NewStyle().Foreground(lipgloss.Color("117"))},
	compKeyword:    {badge: complete.KindBadge(compKeyword), style: lipgloss.NewStyle().Foreground(lipgloss.Color("176"))},
	compType:       {badge: complete.KindBadge(compType), style: lipgloss.NewStyle().Foreground(lipgloss.Color("75"))},
}

// completionItem はポップアップに表示する 1 候補。
type completionItem = complete.Item

const maxPopupVisibleItems = 8

// completionState はエディタ入力中の補完ポップアップ状態を保持する。
type completionState struct {
	open         bool
	manual       bool
	items        []completionItem
	selected     int
	scrollTop    int
	replaceStart int
	replaceEnd   int
	prefix       string
}

func (c *completionState) close() {
	c.open = false
	c.manual = false
	c.items = nil
	c.selected = 0
	c.scrollTop = 0
	c.replaceStart = 0
	c.replaceEnd = 0
	c.prefix = ""
}

func (c *completionState) move(delta int) {
	if !c.open || len(c.items) == 0 {
		return
	}
	n := len(c.items)
	c.selected = (c.selected + delta) % n
	if c.selected < 0 {
		c.selected += n
	}
	c.ensureVisible()
}

func (c *completionState) ensureVisible() {
	if c.selected < c.scrollTop {
		c.scrollTop = c.selected
	}
	if c.selected >= c.scrollTop+maxPopupVisibleItems {
		c.scrollTop = c.selected - maxPopupVisibleItems + 1
	}
	maxTop := len(c.items) - maxPopupVisibleItems
	if maxTop < 0 {
		maxTop = 0
	}
	if c.scrollTop > maxTop {
		c.scrollTop = maxTop
	}
	if c.scrollTop < 0 {
		c.scrollTop = 0
	}
}

func (c *completionState) current() (completionItem, bool) {
	if !c.open || len(c.items) == 0 || c.selected < 0 || c.selected >= len(c.items) {
		return completionItem{}, false
	}
	return c.items[c.selected], true
}

func buildCompletions(
	code string,
	hl highlight.Lines,
	row, col int,
	manual bool,
	isLaravel bool,
	proj runner.ProjectSymbols,
) (complete.Context, []completionItem) {
	return complete.Build(code, hl, row, col, manual, isLaravel, proj)
}
