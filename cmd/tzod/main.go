//go:build !js

package main

import (
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"tzod/internal/client"
)

func main() {
	var opt client.Options
	data := flag.String("data", "", "directory with game data; by default it is looked for next to the program")
	flag.StringVar(&opt.Connect, "connect", "", "join a server at once, e.g. 192.168.1.5:8080")
	flag.StringVar(&opt.Play, "play", "", "start a game with bots on this map at once")
	flag.StringVar(&opt.Scenario, "scenario", "", "start a scenario from data/campaign at once")
	flag.IntVar(&opt.Bots, "bots", -1, "number of bots for -play")
	flag.BoolVar(&opt.Night, "night", false, "night mode for -play")
	flag.BoolVar(&opt.Demo, "demo", false, "let the computer drive")
	flag.BoolVar(&opt.FullScreen, "fullscreen", false, "start in full screen, this time only")
	flag.DurationVar(&opt.Network.Lag, "lag", 0, "artificial network delay, half of it in each direction")
	flag.DurationVar(&opt.Network.Jitter, "lag-jitter", 0, "random delay added in each direction, at most this")
	flag.Float64Var(&opt.Network.LossPercent, "lag-loss", 0, "percent of messages lost in each direction, alone and in bursts; they come late, as over TCP")
	flag.StringVar(&opt.Shot, "shot", "", "save a picture to this file and quit")
	flag.DurationVar(&opt.ShotAt, "shot-at", 5*time.Second, "when to save the picture")
	flag.Parse()
	opt.Password = os.Getenv("TZOD_PASSWORD")

	opt.Data = os.DirFS(findData(*data))
	if err := client.Run(opt); err != nil {
		slog.Error("the game has failed", "err", err)
		os.Exit(1)
	}
}

func findData(dir string) string {
	if dir != "" {
		return dir
	}
	if exe, err := os.Executable(); err == nil {
		near := filepath.Join(filepath.Dir(exe), "data")
		if _, err := os.Stat(near); err == nil {
			return near
		}
	}
	return "data"
}
