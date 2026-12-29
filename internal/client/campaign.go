package client

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	lua "github.com/yuin/gopher-lua"

	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

// The campaign is a list of deathmatches with certain opponents. A victory
// gives as many stars as the difficulty is, from one to three. The next tier
// opens when all maps of the previous one have at least one star.

type tier struct {
	title    string
	missions []mission
}

type mission struct {
	mapName string
	frags   int
	minutes float64
	bots    []server.Bot
}

const campaignFile = "dmcampaign.cfg"

// loadCampaign reads the description, which is a program in Lua.
func loadCampaign(data fs.FS) ([]tier, error) {
	code, err := fs.ReadFile(data, campaignFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l := lua.NewState(lua.Options{SkipOpenLibs: true}) // tables only
	defer l.Close()
	if err := l.DoString(string(code)); err != nil {
		return nil, err
	}
	table := func(v lua.LValue) *lua.LTable {
		if t, ok := v.(*lua.LTable); ok {
			return t
		}
		return &lua.LTable{}
	}
	text := func(t *lua.LTable, name string) string { return lua.LVAsString(t.RawGetString(name)) }
	number := func(t *lua.LTable, name string) float64 { return float64(lua.LVAsNumber(t.RawGetString(name))) }

	bots := table(l.GetGlobal("bots"))
	var tiers []tier
	for _, t := range each(table(l.GetGlobal("tiers"))) {
		next := tier{title: text(table(t), "title")}
		for _, m := range each(table(table(t).RawGetString("maps"))) {
			m := table(m)
			x := mission{mapName: text(m, "map_name"), frags: int(number(m, "fraglimit")), minutes: number(m, "timelimit")}
			for _, name := range each(table(m.RawGetString("bot_names"))) {
				b, ok := bots.RawGetString(lua.LVAsString(name)).(*lua.LTable)
				if !ok {
					return nil, fmt.Errorf("%s: unknown bot %q", campaignFile, name)
				}
				x.bots = append(x.bots, server.Bot{Nick: text(b, "nick"), Class: text(b, "platform_class"), Skin: text(b, "skin"), Team: int(number(b, "team"))})
			}
			next.missions = append(next.missions, x)
		}
		tiers = append(tiers, next)
	}
	return tiers, nil
}

func each(t *lua.LTable) []lua.LValue {
	var list []lua.LValue
	for i := 1; i <= t.Len(); i++ {
		list = append(list, t.RawGetInt(i))
	}
	return list
}

func (t tier) key(i int) string { return t.title + "/" + t.missions[i].mapName }

// open reports whether the tier can be played.
func (s *settings) tierOpen(tiers []tier, i int) bool {
	if i == 0 {
		return true
	}
	for j := range tiers[i-1].missions {
		if s.Stars[tiers[i-1].key(j)] == 0 {
			return false
		}
	}
	return s.tierOpen(tiers, i-1)
}

// campaignGame is the mission that is being played.
type campaignGame struct{ tier, mission int }

// startMission plays a map of the campaign.
func (a *app) startMission(at campaignGame) {
	a.leave("")
	m := a.tiers[at.tier].missions[at.mission]
	data, err := fs.ReadFile(a.assets.data, mapPath(m.mapName)) // not the map of the player
	if err != nil {
		a.fail(err)
		return
	}
	bots := slices.Clone(m.bots)
	for i := range bots {
		bots[i].Difficulty = sim.Difficulty(a.set.Difficulty)
	}
	hello := a.hello()
	hello.Team = 0
	a.host("", hello, server.Config{
		Maps: []server.MapFile{{Name: m.mapName, Data: data}}, Roster: bots, FragLimit: m.frags,
		TimeLimit: time.Duration(m.minutes * float64(time.Minute)),
		Break:     time.Hour, // there is no next round, the player chooses what to do
	})
	if a.link != nil {
		a.mission = &at
	}
}

// victory reports whether the player has more points than every bot.
func victory(players []protocol.Player, me uint32) bool {
	i := slices.IndexFunc(players, func(p protocol.Player) bool { return p.ID == me })
	return i >= 0 && !slices.ContainsFunc(players, func(p protocol.Player) bool { return p.Bot && p.Score >= players[i].Score })
}

// endMission remembers the result of the campaign.
func (a *app) endMission() {

	a.won = victory(a.game.order, a.game.me)
	if key := a.tiers[a.mission.tier].key(a.mission.mission); a.won && a.set.Stars[key] < a.set.Difficulty+1 {
		if a.set.Stars == nil {
			a.set.Stars = map[string]int{}
		}
		a.set.Stars[key] = a.set.Difficulty + 1
		a.saveSettings()
	}
	a.menu = (*shell).resultPage
}

// nextMission returns what to play after a victory, if there is anything.
func (a *app) nextMission() (campaignGame, bool) {
	at := *a.mission
	if at.mission++; at.mission == len(a.tiers[at.tier].missions) {
		at.tier, at.mission = at.tier+1, 0
	}
	return at, at.tier < len(a.tiers) && a.set.tierOpen(a.tiers, at.tier)
}
