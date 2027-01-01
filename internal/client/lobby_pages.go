package client

import (
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"

	"tzod/internal/protocol"
	"tzod/internal/sim"
)

func (s *shell) lobbyPage() {
	switch l := s.a.lobby; {
	case l == nil:
		s.a.leave("")
	case l.room == nil && l.asking != 0:
		s.lockedPage(l)
	case l.room == nil:
		s.roomsPage(l)
	case l.choosing:
		s.roomMapPage(l)
	default:
		s.roomPage(l)
	}
	if l := s.a.lobby; l != nil && l.room != nil && !l.wakeUntil.IsZero() {
		s.wakeUp(l)
	}
}

const (
	lobbySide = 300
	lockField = "room password"
	keyField  = "room key"
)

func (s *shell) wakeUp(l *lobbyState) {
	left := int(math.Ceil(max(0, time.Until(l.wakeUntil).Seconds())))
	what := s.trf("Another player gets the room in %d", left)
	if len(l.room.Members) == 1 {
		what = s.trf("The room will be closed in %d", left)
	}
	r := rect{(s.width - 460) / 2, s.height/2 - 50, 460, 100}
	s.dim(150)
	s.draw(func(dst *canvas) {
		fillRect(dst, r, dst.sprites.look().field)
		strokeRect(dst, r, dst.sprites.look().chosen)
	})
	s.title(r.x+r.w/2, r.y+18, s.tr("Are you here?"), alignCenter)
	s.label(r.x+r.w/2, r.y+52, what, alignCenter, s.sprites.look().notice)
	s.label(r.x+r.w/2, r.y+72, s.tr("Move the mouse or press any key"), alignCenter, fade(0.8))
}

func (s *shell) lockedPage(l *lobbyState) {
	_, leave := s.head(s.tr("Online game"))
	if leave {
		l.asking, l.key = 0, ""
		s.focus = ""
		return
	}
	s.lobbyNotice(l)
	const w, h = 420, 150
	r := rect{(s.width - w) / 2, (s.height - h) / 2, w, h}
	s.panel(r)
	s.title(r.x+w/2, r.y+18, s.tr("The room has a password"), alignCenter)
	enter := s.focus == keyField && s.in.pressed(ebiten.KeyEnter)
	s.secret(keyField, rect{r.x + 60, r.y + 50, w - 120, 28}, &l.key, protocol.MaxRoomPassword)
	if s.bigButton(rect{r.x + w/2 - 70, r.y + h - 50, 140, 34}, s.tr("Join"), true, "") || enter {
		s.a.order(protocol.Order{Action: protocol.ActJoin, Target: l.asking, Password: l.key})
	}
}

func drawNews(dst *canvas, assets *assets, text string) {
	size := dst.size()
	r := rect{8, float32(size.Y) - 24, float32(size.X) - 16, 22}
	fillRect(dst, r, dst.sprites.look().field)
	strokeRect(dst, r, dst.sprites.look().chosen)
	dst.write(assets.sprites.text(), assets.trf("Message of the server: %s", text), r.x+r.w/2, r.y+5, alignCenter, dst.sprites.look().notice)
}

func (s *shell) closePage() {
	a := s.a
	_, leave := s.head(s.tr("Close the room"))
	back := (*shell).lobbyPage
	if a.game != nil {
		back = (*shell).pausePage
	}
	l := a.lobby
	if leave || l == nil || l.room == nil || l.room.Owner != l.me {
		a.open(back)
		return
	}
	const w, h = 460, 130
	r := rect{(s.width - w) / 2, (s.height - h) / 2, w, h}
	s.panel(r)
	s.title(r.x+w/2, r.y+18, s.tr("Close the room for everybody?"), alignCenter)
	s.label(r.x+w/2, r.y+48, s.tr("The game ends, the players return to the list of rooms"), alignCenter, fade(0.8))
	if s.bigButton(rect{r.x + w/2 - 80, r.y + h - 48, 160, 34}, s.tr("Close"), true, "") {
		a.order(protocol.Order{Action: protocol.ActClose})
		a.open(back)
	}
}

func (s *shell) peoplePage() {
	a := s.a
	area, leave := s.head(s.tr("Players of the room"))
	l := a.lobby
	if leave || l == nil || l.room == nil || l.room.Owner != l.me {
		a.open((*shell).pausePage)
		return
	}
	s.panel(area)
	row := min(36, (area.h-20)/float32(max(1, len(l.room.Members))))
	y := area.y + 10
	for _, m := range l.room.Members {
		s.tank(m.Skin, area.x+32, y+row/2, row, sim.Vec2{Y: -1})
		s.label(area.x+58, y+row/2-6, protocol.Marked(m.Nick, m.ID), alignLeft, opaque)
		if m.ID != l.me && s.button(rect{area.x + area.w - 216, y + 3, 200, min(28, row-6)}, s.tr("Remove from the room"), false, "") {
			a.order(protocol.Order{Action: protocol.ActRemove, Target: m.ID})
		}
		y += row
	}
}

func (s *shell) lobbyNotice(l *lobbyState) {
	if l.notice != "" && s.a.ticks-l.noticeAt < noticeTime {
		s.label(s.width/2, s.height-18, l.notice, alignCenter, s.sprites.look().notice)
	}
}

func (s *shell) roomsPage(l *lobbyState) {
	a := s.a
	area, leave := s.head(s.tr("Online game"))
	if leave {
		a.leave("")
		return
	}
	s.lobbyNotice(l)
	side := rect{area.x + area.w - lobbySide, area.y, lobbySide, area.h}
	s.panel(side)
	x, y, w := side.x+16, side.y+16, side.w-32
	if s.bigButton(rect{x, y, w, 48}, s.tr("Quick game"), true, s.tr("Play at once with those who are here, bots fill the empty places")) {
		a.order(protocol.Order{Action: protocol.ActQuick})
	}
	y += 58
	if s.bigButton(rect{x, y, w, 38}, s.tr("New room"), false, s.tr("Choose a map and rules and wait for others")) {
		a.order(protocol.Order{Action: protocol.ActCreate, Settings: a.usualRoom()})
	}
	y += 64
	if s.press(rect{x, y, w, 72}, false, s.tr("Name, tank and team")) {
		s.tab = 0
		s.openSettings((*shell).lobbyPage)
		return
	}
	s.tank(a.set.Skin, x+36, y+36, 50, sim.Direction(float32(s.spin*0.7)))
	s.label(x+72, y+18, s.fit(protocol.Marked(a.set.Nick, l.me), w-80), alignLeft, opaque)
	s.label(x+72, y+40, s.tr(className(a.set.Class)), alignLeft, fade(0.7))
	s.label(x, side.y+side.h-24, s.trf("Players on the server: %d", l.online), alignLeft, fade(0.7))

	list := rect{area.x, area.y, area.w - lobbySide - 16, area.h}
	s.panel(list)
	s.caption(list.x+16, list.y+14, s.tr("Rooms"))
	if l.ping > 0 {
		s.label(list.x+list.w-20, list.y+14, s.trf("Your ping: %d ms", l.ping), alignRight, fade(0.7))
	}
	if len(l.rooms) == 0 {
		s.label(list.x+list.w/2, list.y+80, s.tr("There are no rooms yet. Start a quick game or open a room"), alignCenter, fade(0.6))
		return
	}
	const row = 52
	inner := rect{list.x + 10, list.y + 36, list.w - 20, list.h - 46}
	shown := max(1, int(inner.h/row))
	s.scrolled(inner, &s.scroll, len(l.rooms), shown)
	for i := range min(shown, len(l.rooms)-s.scroll) {
		r := l.rooms[s.scroll+i]
		place := rect{inner.x, inner.y + float32(i)*row, inner.w, row - 6}
		if s.press(place, false, s.tr("Join")) {
			if r.Locked {
				l.asking, l.key, s.focus = r.ID, "", keyField
				return
			}
			a.order(protocol.Order{Action: protocol.ActJoin, Target: r.ID})
		}
		name, state := r.Owner, s.tr("waiting")
		if r.Quick {
			name = s.tr("Quick game")
		}
		if r.Playing {
			state = s.tr("playing")
		}
		if r.Locked {
			state = s.tr("password") + ", " + state
		}
		where := l.mapName(r.Map)
		if r.Quick {
			where = s.tr("maps in turn")
		}
		s.label(place.x+12, place.y+8, s.fit(name, place.w-230), alignLeft, opaque)
		s.label(place.x+12, place.y+27, s.fit(where, place.w-230), alignLeft, fade(0.7))
		s.label(place.x+place.w-12, place.y+8, s.trf("Players: %d of %d", r.Players, r.Seats), alignRight, opaque)
		s.label(place.x+place.w-12, place.y+27, state, alignRight, fade(0.7))
	}
}

func (s *shell) roomMapPage(l *lobbyState) {
	area, leave := s.head(s.tr("Choose a map"))
	name := l.mapName(l.draft.Map)
	s.mapGrid(area, l.maps, &name)
	if name != l.mapName(l.draft.Map) {
		for i := range l.maps {
			if l.maps[i] == name {
				l.draft.Map = uint16(i)
				leave = true
			}
		}
	}
	if leave {
		l.choosing = false
		s.focus = ""
	}
}

func (s *shell) roomPage(l *lobbyState) {
	a, r := s.a, l.room
	title := s.tr("Quick game")
	if !r.Quick {
		title = s.trf("Room of %s", ownerOf(r))
	}
	area, leave := s.head(title)
	if leave {
		a.order(protocol.Order{Action: protocol.ActLeave})
		return
	}
	s.lobbyNotice(l)
	owner := r.Owner == l.me
	side := rect{area.x + area.w - lobbySide - 40, area.y, lobbySide + 40, area.h}
	s.panel(side)
	s.roomSettings(l, rect{side.x + 14, side.y + 12, side.w - 28, side.h - 24}, owner)
	s.roomMembers(l, rect{area.x, area.y, area.w - side.w - 16, area.h}, owner)
}

func ownerOf(r *protocol.Room) string {
	for _, m := range r.Members {
		if m.ID == r.Owner {
			return protocol.Marked(m.Nick, m.ID)
		}
	}
	return "?"
}

func (s *shell) roomSettings(l *lobbyState, r rect, owner bool) {
	mine := owner && !l.room.Playing
	d := &l.draft
	x, y := r.x, r.y
	name := l.mapName(d.Map)
	picture := rect{x, y, r.w, 170}
	if mine && s.press(picture, false, s.tr("Choose a map")) {
		l.choosing = true
		s.scroll, s.filter, s.reveal = 0, "", true
		return
	}
	s.mapPicture(name, picture.shrink(4), opaque)
	y += 178
	s.caption(x, y, s.fit(name, r.w))
	y += 24
	const row = 30
	line := func(text string) rect {
		s.label(x, y+6, text, alignLeft, opaque)
		y += row
		return rect{x + 160, y - row, r.w - 160, 24}
	}
	number := func(id, text string, value, lo, hi int, zero string) int {
		place := line(text)
		shown := itoa(value)
		if value == 0 && zero != "" {
			shown = zero
		}
		if mine {
			s.number(id, place, &value, lo, hi, shown)
		} else {
			s.label(place.x+place.w/2, place.y+6, shown, alignCenter, fade(0.8))
		}
		return value
	}
	toggle := func(text string, value bool) bool {
		place := line(text)
		if !mine {
			s.label(place.x+place.w/2, place.y+6, s.tr(yesNo(value)), alignCenter, fade(0.8))
		} else if s.button(place, s.tr(yesNo(value)), value, "") {
			return !value
		}
		return value
	}
	none := s.tr("none")
	d.Seats = uint8(number("seats", s.tr("Places"), int(d.Seats), max(2, len(l.room.Members)), mostRoomSeats, ""))
	d.Bots = uint8(number("bots", s.tr("Bots"), int(d.Bots), 0, mostRoomBots, none))
	place := line(s.tr("Difficulty"))
	level := min(2, int(d.Difficulty))
	if !mine {
		s.label(place.x+place.w/2, place.y+6, s.tr(difficulties[level]), alignCenter, fade(0.8))
	} else if s.button(place, s.tr(difficulties[level]), false, "") {
		d.Difficulty = uint8((level + 1) % 3)
	}
	place = line(s.tr("Teams"))
	teams := itoa(int(d.Teams))
	if d.Teams == 0 {
		teams = none
	}
	if !mine {
		s.label(place.x+place.w/2, place.y+6, teams, alignCenter, fade(0.8))
	} else if s.button(place, teams, d.Teams > 0, "") {
		d.Teams = nextTeams(d.Teams)
	}
	d.Frags = uint16(number("frags", s.tr("Frag limit"), int(d.Frags), 0, 100, none))
	d.Minutes = uint16(number("minutes", s.tr("Time limit, min"), int(d.Minutes), 0, 60, none))
	d.Night = toggle(s.tr("Night"), d.Night)
	d.Heavy = toggle(s.tr("Heavy tanks"), d.Heavy)
	if l.room.Quick {
		return
	}
	place = line(s.tr("Password"))
	if !mine {
		s.label(place.x+place.w/2, place.y+6, s.tr(yesNo(l.room.Locked)), alignCenter, fade(0.8))
		if owner {
			s.closeButton(rect{x, y + 6, r.w, 28})
		}
		return
	}
	if l.room.Locked {
		if s.button(rect{place.x + place.w - 24, place.y, 24, place.h}, "x", false, s.tr("Remove the password")) {
			l.lock, l.lockSent, s.focus = "", "", ""
			s.a.order(protocol.Order{Action: protocol.ActLock})
		}
		place.w -= 28
	}
	if s.focus == lockField && s.in.pressed(ebiten.KeyEnter) {
		s.focus = ""
	}
	s.field(lockField, place, &l.lock, protocol.MaxRoomPassword)
	half := (r.w - 8) / 2
	s.closeButton(rect{x + half + 8, y + 6, half, 28})
	if s.button(rect{x, y + 6, half, 28}, s.tr("Reset the room"), false, s.tr("Usual settings, no password and no teams")) {
		s.focus = ""
		s.a.resetRoom()
	}
}

func (s *shell) closeButton(r rect) {
	if s.button(r, s.tr("Close the room"), false, s.tr("Close the room for everybody?")) {
		s.focus = ""
		s.a.open((*shell).closePage)
	}
}

func nextTeams(now uint8) uint8 {
	switch {
	case now == 0:
		return 2
	case now >= sim.MaxTeam:
		return 0
	}
	return now + 1
}

func (s *shell) roomMembers(l *lobbyState, r rect, owner bool) {
	a, room := s.a, l.room
	s.panel(r)
	s.caption(r.x+16, r.y+14, s.trf("Players: %d of %d", len(room.Members), room.Settings.Seats))
	const bottom = 64
	row := min(36, (r.h-36-bottom)/float32(max(1, len(room.Members))))
	y := r.y + 36
	for _, m := range room.Members {
		tone := opaque
		if m.ID == l.me {
			tone = s.sprites.look().own
		}
		s.tank(m.Skin, r.x+32, y+row/2, row, sim.Vec2{Y: -1})
		s.label(r.x+58, y+row/2-6, s.fit(protocol.Marked(m.Nick, m.ID), 230), alignLeft, tone)
		state := s.tr("not ready")
		switch {
		case m.Away:
			state = s.tr("no connection")
		case m.ID == room.Owner:
			state = s.tr("owner")
		case m.Ready:
			state = s.tr("ready")
		case room.Quick:
			state = ""
		}
		if m.Team > 0 {
			s.label(r.x+300, y+row/2-6, s.trf("team %d", m.Team), alignLeft, fade(0.8))
		}
		s.label(r.x+r.w-60, y+row/2-6, state, alignRight, fade(0.8))
		if owner && m.ID != l.me && s.button(rect{r.x + r.w - 44, y + 3, 28, min(24, row-6)}, "x", false, s.tr("Remove from the room")) {
			a.order(protocol.Order{Action: protocol.ActRemove, Target: m.ID})
		}
		y += row
	}
	me := l.member(l.me)
	if me == nil {
		return
	}
	action := rect{r.x + r.w - 216, r.y + r.h - 52, 200, 38}
	if room.Playing {
		if s.bigButton(action, s.tr("Enter the game"), true, "") {
			a.order(protocol.Order{Action: protocol.ActEnter})
		}
		return
	}
	if teams := int(room.Settings.Teams); teams > 0 {
		s.label(r.x+16, action.y+12, s.tr("Your team"), alignLeft, opaque)
		team := int(me.Team)
		if s.number("my team", rect{r.x + 130, action.y + 6, 120, 26}, &team, 1, teams, itoa(team)) {
			me.Team = uint8(team)
			a.order(protocol.Order{Action: protocol.ActTeam, Target: uint32(team)})
		}
	}
	ready, needed := l.readiness()
	switch {
	case owner && ready < needed:
		s.label(action.x+action.w, action.y+12, s.trf("Ready: %d, needed: %d", ready, needed), alignRight, fade(0.8))
	case owner:
		if s.bigButton(action, s.tr("Start"), true, "") {
			a.sendSettings()
			a.order(protocol.Order{Action: protocol.ActStart})
		}
	default:
		if s.bigButton(action, s.tr(readiness(me.Ready)), !me.Ready, "") {
			a.order(protocol.Order{Action: protocol.ActReady, On: !me.Ready})
		}
	}
}

func readiness(ready bool) string {
	if ready {
		return "Not ready"
	}
	return "Ready"
}

func (g *game) roundEndText(left int) string {
	if g.lastRound {
		return g.assets.trf("The game is over. Back to the room in %d", left)
	}
	return g.assets.trf("The round is over. Next one in %d", left)
}
