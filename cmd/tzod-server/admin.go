package main

import (
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"

	"tzod/internal/admin"
	"tzod/internal/lobby"
	"tzod/internal/server"
)

type desk struct{ *lobby.Lobby }

func (d desk) State() (admin.State, error) {
	o, err := d.Look()
	s := admin.State{Limit: o.Limit, Shut: o.Shut, Rooms: []admin.Room{}, Guests: []admin.Guest{}}
	for _, r := range o.Rooms {
		s.Rooms = append(s.Rooms, admin.Room(r))
	}
	for _, g := range o.Guests {
		s.Guests = append(s.Guests, admin.Guest{
			ID: g.ID, Name: g.Name, Address: plainAddress(g.Address), Room: g.Room,
			Ping: int64(math.Ceil(g.Ping.Seconds() * 1000)), Here: int64(g.Here.Seconds()), Away: g.Away,
		})
	}
	return s, err
}

func plainAddress(s string) string {
	if p, err := netip.ParsePrefix(s); err == nil && p.IsSingleIP() {
		return p.Addr().String()
	}
	return s
}

func openStore(opt options, log *slog.Logger) (*admin.Store, error) {
	if opt.rooms == 0 {
		return nil, errors.New("the admin page is only for a server with -rooms")
	}
	if _, err := fs.Stat(os.DirFS(opt.admin), "index.html"); err != nil {
		return nil, err
	}
	if !local(opt.addr) {
		return nil, errors.New("the path of the admin page can be read on its way without HTTPS: listen on localhost behind a proxy")
	}
	return admin.OpenStore(opt.state, log)
}

func local(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	ip, _ := netip.ParseAddr(host)
	return err == nil && (host == "localhost" || ip.IsLoopback())
}

func withAdmin(opt options, store *admin.Store, l *lobby.Lobby, e *server.Entrance, log *slog.Logger, others http.Handler) http.Handler {
	return admin.New(admin.Config{
		Game: desk{l}, Store: store, Files: os.DirFS(opt.admin), Most: opt.mostRooms, Log: log,
		From: func(r *http.Request) string { return plainAddress(e.Address(r)) },
	}, others)
}
