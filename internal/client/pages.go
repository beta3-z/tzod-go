package client

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/protocol"
	"tzod/internal/server"
	"tzod/internal/sim"
)

func (s *shell) mainPage() {
	type entry struct {
		label, tip string
		act        func()
	}
	a := s.a
	list := []entry{
		{label: "Campaign", tip: s.tr("Battles one after another, with stars for victories"), act: func() { a.open((*shell).campaignPage) }},
		{label: "Play with bots", tip: s.tr("Choose a map, opponents and rules"), act: func() { a.open((*shell).setupPage) }},
		{label: "Join a server", tip: s.tr("Play with others"), act: func() { a.open((*shell).joinPage) }},
	}
	if canHost {
		list = append(list,
			entry{label: "Host a server", tip: s.tr("Others can join the game on this computer"), act: func() { a.open((*shell).hostPage) }},
			entry{label: "Map editor", act: a.openEditor})
	}
	list = append(list, entry{label: "Settings", act: func() { s.openSettings((*shell).mainPage) }})
	if canHost {
		list = append(list, entry{label: "Quit", act: func() { a.quit = true }})
	}
	const w, h, gap = 300, 42, 8
	head := float32(40)
	if s.modern() {
		head = 0
	}
	x, y := float32(48), (s.height-float32(len(list))*(h+gap)-20-head)/2
	s.panel(rect{x - 20, y - 20, w + 40, float32(len(list))*(h+gap) + 32 + head})
	if head > 0 {
		s.title(x+w/2, y, s.tr("TANK: ZONE OF DEATH"), alignCenter)
	}
	y += head
	for _, e := range list {
		if s.bigButton(rect{x, y, w, h}, s.tr(e.label), false, e.tip) {
			e.act()
			return
		}
		y += h + gap
	}

	card := rect{s.width - 260, s.height - 130, 220, 90}
	if s.press(card, false, s.tr("Name, tank and team")) {
		s.tab = 0
		s.openSettings((*shell).mainPage)
		return
	}
	s.tank(a.set.Skin, card.x+46, card.y+45, 60, sim.Direction(float32(s.spin*0.7)))
	s.label(card.x+92, card.y+28, s.fit(a.set.Nick, 120), alignLeft, opaque)
	s.label(card.x+92, card.y+48, s.tr(className(a.set.Class)), alignLeft, fade(0.7))
}

func className(class string) string {
	if class == "heavy" {
		return "heavy"
	}
	return "normal"
}

func (s *shell) setupPage() { s.setup(false) }
func (s *shell) hostPage()  { s.setup(true) }

func (s *shell) setup(public bool) {
	a, set := s.a, &s.a.set
	title := s.tr("Play with bots")
	if public {
		title = s.tr("New server")
	}
	area, leave := s.head(title)
	if leave {
		a.saveSettings()
		a.open((*shell).mainPage)
		return
	}
	const side = 348
	s.mapGrid(rect{area.x, area.y, area.w - side - 16, area.h}, s.maps, &set.Map)

	r := rect{area.x + area.w - side, area.y, side, area.h}
	s.panel(r)
	x, y, w := r.x+12, r.y+10, r.w-24
	const row = 28
	s.caption(x, y+5, s.fit(set.Map, w))
	y += row
	line := func(text string) rect {
		s.label(x, y+6, text, alignLeft, opaque)
		y += row
		return rect{x + 150, y - row, w - 150, 24}
	}
	s.count("frags", line(s.tr("Frag limit")), &set.Frags, 100)
	s.count("minutes", line(s.tr("Time limit, min")), &set.Minutes, 60)
	s.count("team", line(s.tr("Your team")), &set.Team, sim.MaxTeam)
	if s.button(line(s.tr("Night")), s.tr(yesNo(set.Night)), set.Night, "") {
		set.Night = !set.Night
	}
	if public {
		place := line(s.tr("Password"))
		if place.has(s.in.x, s.in.y) {
			s.tip = s.tr("Leave it empty to let everyone in")
		}
		s.field("lock", place, &a.lock, maxPassword)
	}
	y += 8
	s.caption(x, y+5, s.trf("Bots: %d", len(set.Roster)))
	for i, name := range difficulties {
		if s.button(rect{x + 108 + float32(i)*74, y, 70, 24}, s.tr(name), false, s.tr("Make all bots like this")) {
			set.Difficulty = i
			for j := range set.Roster {
				set.Roster[j].Difficulty = sim.Difficulty(i)
			}
		}
	}
	y += row + 2
	s.roster(x, &y, w, r.y+r.h-56)

	action, addr, home := "Start", "", page((*shell).setupPage)
	if public {
		action, addr, home = "Host", ":8080", (*shell).hostPage
		if ips := localAddresses(); len(ips) > 0 {
			s.label(area.x+area.w, s.height-18, s.fit(s.trf("Address for other players: %s (port 8080)", strings.Join(ips, ", ")), area.w), alignRight, s.sprites.look().notice)
		}
	}
	if s.bigButton(rect{x, r.y + r.h - 48, w, 38}, s.tr(action), true, "") {
		a.saveSettings()
		a.home = home
		a.start(addr)
	}
}

const maxPassword = 40

var difficulties = [3]string{"easy", "medium", "hard"}

func (s *shell) count(id string, r rect, value *int, most int) {
	shown := itoa(*value)
	if *value == 0 {
		shown = s.tr("none")
	}
	s.number(id, r, value, 0, most, shown)
}

const maxBots = 15

func (s *shell) roster(x float32, y *float32, w, bottom float32) {
	set := &s.a.set
	row := min(28, (bottom-*y-30)/float32(max(1, len(set.Roster))))
	drop := -1
	for i := range set.Roster {
		b, h := &set.Roster[i], row-4
		face := rect{x, *y, 26, h}
		if s.press(face, false, s.tr("Another tank")) {
			b.Skin = s.skins[(slices.Index(s.skins, b.Skin)+1)%len(s.skins)]
		}
		s.tank(b.Skin, face.x+13, face.y+h/2, h+2, sim.Vec2{Y: -1})
		s.field(fmt.Sprint("bot", i), rect{x + 30, *y, 100, h}, &b.Nick, 24)
		d := min(2, max(0, int(b.Difficulty)))
		if s.button(rect{x + 134, *y, 72, h}, s.tr(difficulties[d]), false, s.tr("Difficulty")) {
			b.Difficulty = sim.Difficulty((d + 1) % 3)
		}
		team := s.tr("none")
		if b.Team > 0 {
			team = itoa(b.Team)
		}
		if (rect{x + 210, *y, 82, h}).has(s.in.x, s.in.y) {
			s.tip = s.tr("Team")
		}
		s.number(fmt.Sprint("team of bot", i), rect{x + 210, *y, 82, h}, &b.Team, 0, sim.MaxTeam, team)
		if s.button(rect{x + w - 28, *y, 28, h}, "x", false, s.tr("Remove")) {
			drop = i
		}
		*y += row
	}
	if drop >= 0 {
		set.Roster = slices.Delete(set.Roster, drop, drop+1)
		s.focus = ""
	}
	if n := len(set.Roster); n < maxBots && s.button(rect{x, *y, w, 24}, s.tr("Add a bot"), false, "") {
		set.Roster = append(set.Roster, server.UsualBots(n+1, sim.Difficulty(set.Difficulty))[n])
	}
}

func (s *shell) mapGrid(r rect, maps []string, chosen *string) {
	s.label(r.x, r.y+6, s.tr("Search"), alignLeft, opaque)
	if s.field("filter", rect{r.x + 70, r.y, min(260, r.w-70), 24}, &s.filter, 40) {
		s.scroll = 0
	}
	const cardW, cardH, gap = 176, 150, 8
	cols := max(1, int((r.w+gap)/(cardW+gap)))
	w := (r.w - 10 - gap*float32(cols-1)) / float32(cols)
	area := rect{r.x, r.y + 34, r.w, r.h - 34}
	rows := max(1, int((area.h+gap)/(cardH+gap)))
	h := (area.h - gap*float32(rows-1)) / float32(rows)

	var found []string
	for _, name := range maps {
		if strings.Contains(strings.ToLower(name), strings.ToLower(s.filter)) {
			found = append(found, name)
		}
	}
	lines := (len(found) + cols - 1) / cols
	s.scrolled(area, &s.scroll, lines, rows)
	if s.in.pressed(ebiten.KeyPageDown) {
		s.scroll += rows
	}
	if s.in.pressed(ebiten.KeyPageUp) {
		s.scroll -= rows
	}
	if i := slices.Index(found, *chosen); s.reveal && i >= 0 {
		s.scroll = i/cols - rows/2
	}
	s.reveal = false
	s.scroll = max(0, min(s.scroll, lines-rows))
	for i, name := range found {
		line := i/cols - s.scroll
		if line < 0 || line >= rows {
			continue
		}
		card := rect{r.x + float32(i%cols)*(w+gap), area.y + float32(line)*(h+gap), w, h}
		if s.press(card, name == *chosen, "") {
			*chosen = name
		}
		s.mapPicture(name, rect{card.x + 4, card.y + 4, card.w - 8, card.h - 28}, opaque)
		if slices.Contains(s.ownMaps, name) {
			name = "* " + name
		}
		s.label(card.x+card.w/2, card.y+card.h-18, s.fit(name, card.w-8), alignCenter, opaque)
	}
	if len(found) == 0 {
		s.label(r.x+r.w/2, area.y+40, s.tr("Nothing is found"), alignCenter, fade(0.6))
	}
	if lines > rows {
		bar := rect{r.x + r.w - 4, area.y, 4, area.h}
		part := bar.h * float32(rows) / float32(lines)
		at := bar.y + (bar.h-part)*float32(s.scroll)/float32(lines-rows)
		s.draw(func(dst *canvas) {
			fillRect(dst, bar, dst.sprites.look().field)
			fillRect(dst, rect{bar.x, at, bar.w, part}, dst.sprites.look().edge)
		})
	}
}

func (s *shell) campaignPage() {
	a := s.a
	area, leave := s.head(s.tr("Campaign"))
	if leave {
		a.open((*shell).mainPage)
		return
	}
	s.label(area.x+area.w-3*94-8, 25, s.tr("Difficulty"), alignRight, opaque)
	for i, name := range difficulties {
		if s.button(rect{area.x + area.w - float32(3-i)*94, 18, 90, 26}, s.tr(name), a.set.Difficulty == i, s.trf("Stars for a victory: %d", i+1)) {
			a.set.Difficulty = i
			a.saveSettings()
		}
	}

	files, _ := fs.Glob(s.data, "campaign/*.lua")
	most := 1
	for _, t := range a.tiers {
		most = max(most, len(t.missions))
	}
	const gap, scenarios = 10, 74
	h := (area.h - scenarios) / float32(max(1, len(a.tiers)))
	w := (area.w - gap*float32(most-1)) / float32(most)
	y := area.y
	for i, t := range a.tiers {
		open := a.set.tierOpen(a.tiers, i)
		text := t.title
		if !open {
			text += "   " + s.tr("Win on all maps above to open")
		}
		s.caption(area.x, y, text)
		for j, m := range t.missions {
			card := rect{area.x + float32(j)*(w+gap), y + 18, w, h - 30}
			at := campaignGame{i, j}
			tone := opaque
			if !open {
				tone = fade(0.25)
				s.draw(func(dst *canvas) { fillRect(dst, card, dst.sprites.look().back) })
			} else if s.press(card, false, s.trf("Opponents: %d, frags: %d, minutes: %v", len(m.bots), m.frags, m.minutes)) {
				a.home = (*shell).campaignPage
				a.startMission(at)
				return
			}
			s.mapPicture(m.mapName, rect{card.x + 4, card.y + 4, card.w - 8, card.h - 30}, tone)
			s.label(card.x+8, card.y+card.h-18, s.fit(m.mapName, card.w-80), alignLeft, tone)
			s.stars(card.x+card.w-54, card.y+card.h-13, a.set.Stars[t.key(j)])
		}
		y += h
	}

	s.caption(area.x, y+4, s.tr("Stories"))
	x := area.x
	for _, f := range files {
		if s.bigButton(rect{x, y + 24, 220, 36}, strings.TrimSuffix(path.Base(f), ".lua"), false, "") {
			a.home = (*shell).campaignPage
			a.startScenario(f)
			return
		}
		x += 230
	}
}

func (s *shell) resultPage() {
	a := s.a
	if a.mission == nil || a.game == nil {
		a.open((*shell).campaignPage)
		return
	}
	s.dim(120)
	const w, h = 520, 380
	r := rect{(s.width - w) / 2, (s.height - h) / 2, w, h}
	s.panel(r)
	title := s.tr("Defeat")
	if a.won {
		title = s.tr("Victory!")
	}
	s.title(r.x+w/2, r.y+18, title, alignCenter)
	at := *a.mission
	s.label(r.x+w/2, r.y+46, a.tiers[at.tier].title+": "+a.tiers[at.tier].missions[at.mission].mapName, alignCenter, fade(0.7))
	if a.won {
		s.stars(r.x+w/2-20, r.y+76, a.set.Difficulty+1)
	} else {
		s.label(r.x+w/2, r.y+70, s.tr("You need more points than every opponent"), alignCenter, fade(0.8))
	}
	list := slices.Clone(a.game.order)
	slices.SortStableFunc(list, func(a, b protocol.Player) int { return int(b.Score - a.Score) })
	y := r.y + 104
	s.label(r.x+w-150, y, s.tr("Score"), alignRight, fade(0.6))
	s.label(r.x+w-40, y, s.tr("Deaths"), alignRight, fade(0.6))
	for _, p := range list {
		y += 26
		tone := opaque
		if p.ID == a.game.me {
			tone = s.sprites.look().own
		}
		s.tank(p.Skin, r.x+50, y+6, 24, sim.Vec2{Y: -1})
		s.label(r.x+76, y, p.Nick, alignLeft, tone)
		s.label(r.x+w-150, y, fmt.Sprint(p.Score), alignRight, tone)
		s.label(r.x+w-40, y, fmt.Sprint(p.Deaths), alignRight, tone)
	}
	next, more := a.nextMission()
	x, y := r.x+20, r.y+h-54
	if a.won && more {
		if s.bigButton(rect{x, y, 150, 36}, s.tr("Next map"), true, "") {
			a.startMission(next)
			return
		}
	}
	if s.bigButton(rect{x + 165, y, 150, 36}, s.tr("Again"), !a.won, "") {
		a.startMission(at)
		return
	}
	if s.bigButton(rect{x + 330, y, 150, 36}, s.tr("Campaign"), false, "Esc") || s.escape() {
		a.leave("")
	}
}

func (s *shell) joinPage() {
	a := s.a
	area, leave := s.head(s.tr("Join a server"))
	if leave {
		a.open((*shell).mainPage)
		return
	}
	const w = 460
	r := rect{(s.width - w) / 2, area.y + 60, w, 160 + float32(max(1, len(a.set.Recent)))*34}
	s.panel(r)
	x, y := r.x+20, r.y+20
	enter := (s.focus == "address" || s.focus == "password") && s.in.pressed(ebiten.KeyEnter)
	s.label(x, y+8, s.tr("Address"), alignLeft, opaque)
	s.field("address", rect{x + 80, y, 210, 28}, &a.set.Address, 60)
	to := ""
	if s.bigButton(rect{x + 300, y, 120, 28}, s.tr("Join"), true, "") || enter {
		to = strings.TrimSpace(a.set.Address)
	}
	y += 40
	server := strings.TrimSpace(a.set.Address)
	password := a.passwords[server]
	s.label(x, y+8, s.tr("Password"), alignLeft, opaque)
	if s.secret("password", rect{x + 80, y, 210, 28}, &password, maxPassword) {
		if a.passwords == nil {
			a.passwords = map[string]string{}
		}
		a.passwords[server] = password
	}
	s.label(x+300, y+8, s.tr("if there is one"), alignLeft, fade(0.6))
	y += 48
	if len(a.set.Recent) > 0 {
		s.caption(x, y, s.tr("You have been here"))
	} else {
		s.label(x, y, s.tr("For example, 192.168.1.5:8080"), alignLeft, fade(0.6))
	}
	y += 20
	for _, address := range a.set.Recent {
		if s.button(rect{x, y, w - 40, 28}, address, false, "") {
			to = address
		}
		y += 34
	}
	if to != "" {
		a.set.Address, a.home = to, (*shell).joinPage
		a.join(to)
	}
}

func (s *shell) waitPage() {
	s.dim(160)
	const w, h = 420, 130
	r := rect{(s.width - w) / 2, (s.height - h) / 2, w, h}
	s.panel(r)
	s.title(r.x+w/2, r.y+18, s.tr("Connecting..."), alignCenter)
	s.label(r.x+w/2, r.y+50, s.fit(s.a.notice, w-20), alignCenter, fade(0.8))
	if s.bigButton(rect{r.x + w/2 - 70, r.y + h - 48, 140, 34}, s.tr("Cancel"), false, "Esc") || s.escape() {
		if s.a.lobby != nil {
			s.a.order(protocol.Order{Action: protocol.ActLeave})
			return
		}
		s.a.leave("")
	}
}

func (s *shell) pausePage() {
	a := s.a
	s.dim(110)
	type entry struct {
		label string
		act   func()
	}
	resume := func() { a.pause(false); a.menu = nil }
	list := []entry{{label: "Resume", act: resume}}
	if a.mission != nil {
		at := *a.mission
		list = append(list, entry{label: "Start again", act: func() { a.startMission(at) }})
	}
	list = append(list, entry{label: "Settings", act: func() { s.openSettings((*shell).pausePage) }})
	if a.editor != nil {
		list = append(list, entry{label: "Back to the editor", act: func() { a.leave("") }})
	} else if a.lobby != nil {
		if r := a.lobby.room; r != nil && r.Owner == a.lobby.me && len(r.Members) > 1 {
			list = append(list, entry{label: "Players of the room", act: func() { a.open((*shell).peoplePage) }})
		}
		if r := a.lobby.room; r != nil && r.Owner == a.lobby.me {
			list = append(list, entry{label: "Close the room", act: func() { a.open((*shell).closePage) }})
		}
		list = append(list, entry{label: "Leave the game", act: func() { a.order(protocol.Order{Action: protocol.ActLeave}) }})
	} else {
		list = append(list, entry{label: "Leave the game", act: func() { a.leave("") }})
	}
	const w, bh = 300, 42
	h := 60 + float32(len(list))*(bh+8) + 12
	r := rect{(s.width - w) / 2, (s.height - h) / 2, w, h}
	s.panel(r)
	s.title(r.x+w/2, r.y+20, s.tr("Pause"), alignCenter)
	for i, e := range list {
		if s.bigButton(rect{r.x + 20, r.y + 56 + float32(i)*(bh+8), w - 40, bh}, s.tr(e.label), i == 0, "") {
			e.act()
			return
		}
	}
	if s.escape() {
		resume()
	}
}

func (s *shell) openSettings(from page) {
	s.a.open((*shell).settingsPage)
	s.from = from
	s.findOwnThemes()
}

func (s *shell) settingsPage() {
	a := s.a
	area, leave := s.head(s.tr("Settings"))
	if leave {
		a.saveSettings()
		a.open(s.from)
		return
	}
	x := area.x
	for i, name := range []string{s.tr("Player settings"), s.tr("Controls"), s.tr("Sound and screen")} {
		if s.bigButton(rect{x, area.y, 230, 34}, name, s.tab == i, "") {
			s.tab, s.focus, s.binding, s.scroll = i, "", "", 0
		}
		x += 238
	}
	r := rect{area.x, area.y + 46, min(area.w, 706), area.h - 46}
	s.panel(r)
	[3]func(rect){s.playerTab, s.controlsTab, s.screenTab}[s.tab](rect{r.x + 20, r.y + 20, r.w - 40, r.h - 40})
}

const settingsColumn = 200

func (s *shell) playerTab(r rect) {
	set, x := &s.a.set, r.x+settingsColumn
	y := r.y
	s.label(r.x, y+8, s.tr("Language"), alignLeft, opaque)
	for i, l := range languages {
		if s.button(rect{x + float32(i)*118, y, 110, 28}, languageNames[l], set.Lang == l, "") {
			set.Lang = l
			s.a.applySettings()
		}
	}
	y += 44
	s.label(r.x, y+8, s.tr("Name"), alignLeft, opaque)
	s.field("nick", rect{x, y, 228, 28}, &set.Nick, 24)
	y += 44
	s.label(r.x, y+8, s.tr("Tank"), alignLeft, opaque)
	for i, skin := range s.skins {
		face := rect{x + float32(i%6)*74, y + float32(i/6)*74, 68, 68}
		if s.press(face, set.Skin == skin, skin) {
			set.Skin = skin
		}
		dir := sim.Vec2{Y: -1}
		if set.Skin == skin {
			dir = sim.Direction(float32(s.spin * 0.7))
		}
		s.tank(skin, face.x+34, face.y+34, 58, dir)
	}
	y += float32((len(s.skins)+5)/6)*74 + 10
	s.label(r.x, y+8, s.tr("Class"), alignLeft, opaque)
	for i, class := range []string{"default", "heavy"} {
		tip := s.tr("Fast and easy to control")
		if class == "heavy" {
			tip = s.tr("Much stronger, but slower")
		}
		if s.button(rect{x + float32(i)*118, y, 110, 28}, s.tr(className(class)), className(set.Class) == className(class), tip) {
			set.Class = class
		}
	}
	y += 44
	s.label(r.x, y+8, s.tr("Team"), alignLeft, opaque)
	s.count("team", rect{x, y, 150, 28}, &set.Team, sim.MaxTeam)
	s.label(r.x, r.y+r.h-14, s.tr("Name, tank and team change in the next game"), alignLeft, fade(0.6))
}

func (s *shell) controlsTab(r rect) {
	set, x := &s.a.set, r.x+settingsColumn
	y := r.y
	two := func(label, first, second, tip1, tip2 string, value *bool) {
		s.label(r.x, y+8, label, alignLeft, opaque)
		if s.button(rect{x, y, 150, 28}, first, !*value, tip1) {
			*value = false
		}
		if s.button(rect{x + 158, y, 150, 28}, second, *value, tip2) {
			*value = true
		}
		y += 36
	}
	two(s.tr("Steering"), s.tr("by tank"), s.tr("by screen"), s.tr("Forward, backward and turns"), s.tr("The tank goes where the key points"), &set.Arcade)
	two(s.tr("Aiming"), s.tr("mouse"), s.tr("keys"), s.tr("The left button shoots, the right one swaps weapons"), s.tr("The mouse is not needed"), &set.AimKeys)
	tone := opaque
	if set.AimKeys {
		tone = fade(0.4)
	}
	s.label(r.x, y+8, s.tr("Look ahead"), alignLeft, tone)
	s.slider("look", rect{x, y, 250, 28}, &set.Look, 100)
	s.number("look number", rect{x + 262, y, 130, 28}, &set.Look, 0, 100, itoa(set.Look)+"%")
	y += 42
	row := min(30, (r.y+r.h-y-34)/float32(len(actions)))
	for _, act := range actions {
		tone := opaque
		if !set.AimKeys && (act.id == actGunL || act.id == actGunC || act.id == actGunR) {
			tone = fade(0.4)
		}
		s.label(r.x, y+7, s.tr(act.label), alignLeft, tone)
		keys := set.Keys.keys(act.id)
		for i, k := range keys {
			waits := s.binding == act.id && s.place == i
			text := keyLabel(k)
			if waits {
				text = s.tr("press a key")
			}
			if s.button(rect{x + float32(i)*158, y, 150, row - 4}, text, waits, "") {
				s.binding, s.place = act.id, i
				s.in.keys = nil
			}
		}
		y += row
	}
	if s.binding != "" {
		s.bind()
		s.label(r.x, r.y+r.h-14, s.tr("Esc: cancel.  Backspace: no key"), alignLeft, s.sprites.look().notice)
		return
	}
	if s.button(rect{r.x, r.y + r.h - 24, 180, 24}, s.tr("Usual keys"), false, "") {
		set.Keys = nil
	}
}

func keyLabel(k ebiten.Key) string {
	if k < 0 {
		return "-"
	}
	return strings.TrimPrefix(strings.TrimPrefix(k.String(), "Digit"), "Arrow")
}

func (s *shell) bind() {
	for _, k := range s.in.keys {
		switch {
		case k == ebiten.KeyEscape:
			s.binding = ""
		case k == ebiten.KeyBackspace:
			s.a.set.Keys = s.a.set.Keys.with(s.binding, s.place, -1)
			s.binding = ""
		case k >= ebiten.KeyAlt && k <= ebiten.KeyMeta, reserved(k):
			continue
		default:
			s.a.set.Keys = s.a.set.Keys.with(s.binding, s.place, k)
			s.binding = ""
		}
		s.in.pressed = func(ebiten.Key) bool { return false }
		return
	}
}

const (
	themeRow                     = 36
	sampleHeight, sampleGap      = 64, 12
	pathHeight                   = 20
	problemsTitle, problemHeight = 18, 16
	mostThemeRows, mostProblems  = 5, 5
)

func themeRows(free float32, path bool, problems int) int {
	free -= sampleHeight + 2*sampleGap
	if path {
		free -= pathHeight
	}
	if problems > 0 {
		free -= problemsTitle + float32(min(problems, mostProblems))*problemHeight
	}
	return max(1, min(mostThemeRows, int(free/themeRow)))
}

func (s *shell) screenTab(r rect) {
	set, x := &s.a.set, r.x+settingsColumn
	y := r.y
	for _, v := range []struct {
		label string
		value *int
	}{{label: "Sound", value: &set.Volume}, {label: "Music", value: &set.Music}} {
		s.label(r.x, y+8, s.tr(v.label), alignLeft, opaque)
		moved := s.slider(v.label, rect{x, y, 250, 28}, v.value, 100)
		if typed := s.number(v.label+" number", rect{x + 262, y, 130, 28}, v.value, 0, 100, itoa(*v.value)+"%"); typed || moved {
			s.a.applySettings()
		}
		y += 44
	}
	yes := func(label string, value bool, change func()) {
		s.label(r.x, y+8, label, alignLeft, opaque)
		if s.button(rect{x, y, 110, 28}, s.tr(yesNo(value)), value, "") {
			change()
		}
		y += 44
	}
	yes(s.tr("Full screen"), ebiten.IsFullscreen(), func() { s.a.stepFullScreen(true) })
	yes(s.tr("High detail"), set.Detail, func() { set.Detail = !set.Detail })
	yes(s.tr("Names over tanks"), set.Names, func() {
		set.Names = !set.Names
		s.a.applySettings()
	})
	s.label(r.x, y+8, s.tr("Light of shots"), alignLeft, opaque)
	for i, title := range [lightLevels]string{"Simple", "With shadows", "Soft shadows"} {
		if s.button(rect{x + float32(i)*132, y, 126, 28}, s.tr(title), set.Light == i, "") {
			set.Light = i
			s.a.applySettings()
		}
	}
	y += 44
	yes(s.tr("Relief in the light"), set.Relief, func() {
		set.Relief = !set.Relief
		s.a.applySettings()
	})
	s.label(r.x, y+8, s.tr("Look of the game"), alignLeft, opaque)
	const cols = 3
	total := len(themes) + len(s.ownThemes)
	rows := (total + cols - 1) / cols
	where := userPath(ownThemesFolder)
	shown := min(rows, themeRows(r.y+r.h-y, where != "", len(s.themeProblems)))
	s.scrolled(rect{r.x, y, r.w, float32(shown) * themeRow}, &s.scroll, rows, shown)
	chosen := -1
	for i := s.scroll * cols; i < min(total, (s.scroll+shown)*cols); i++ {
		id, title := "", ""
		if i < len(themes) {
			id, title = themes[i].name, s.tr(themes[i].title)
		} else {
			id = s.ownThemes[i-len(themes)]
			title = strings.TrimPrefix(id, ownThemePrefix)
		}
		at := rect{x + float32(i%cols)*132, y + float32(i/cols-s.scroll)*themeRow, 126, 28}
		if s.button(at, s.fit(title, at.w-10), set.Theme == id, "") {
			s.a.chooseTheme(id)
			chosen = i / cols
		}
	}
	if chosen >= 0 {
		s.scroll = max(s.scroll, chosen+1-themeRows(r.y+r.h-y, where != "", len(s.themeProblems)))
	}
	y += float32(shown)*themeRow + sampleGap
	sample := rect{r.x, y, 480, sampleHeight}
	s.draw(func(dst *canvas) {
		s.drawSample(dst, sample)
	})
	y += sample.h + sampleGap
	if where != "" {
		s.label(r.x, y, s.fit(s.trf("Your own themes: %s", where), r.w), alignLeft, fade(0.6))
		y += pathHeight
	}
	if len(s.themeProblems) > 0 {
		s.label(r.x, y, s.tr("Taken from Classic because of mistakes:"), alignLeft, s.sprites.look().bad)
		for i, problem := range s.themeProblems[:min(mostProblems, len(s.themeProblems))] {
			s.label(r.x, y+problemsTitle+float32(i)*problemHeight, s.fit(problem, r.w), alignLeft, opaque)
		}
	}
}
