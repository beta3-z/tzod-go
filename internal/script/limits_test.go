package script

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestLimitsKeepTheLanguage checks the functions that are replaced.
func TestLimitsKeepTheLanguage(t *testing.T) {
	for code, want := range map[string]string{
		`local a, n = "x", 1; message(a .. n .. "y" .. 2.5)`:                                         "x1y2.5",
		`local function f() return "a", "b" end; message("<" .. f())`:                                "<a",
		`local function f(...) return "<" .. ... end; message(f("a", "b"))`:                          "<a",
		`local function f() return "a", "b" end; message(select("#", "x" .. f()))`:                   "1",
		`message(#("ab" .. "cd") .. tostring("a" .. "b" == "ab") .. -("1" .. "2"))`:                  "4true-12",
		`local t = {["k" .. 1] = "v" .. 1}; for k, v in pairs(t) do message(k .. v) end`:             "k1v1",
		`local s = ""; for i = 1, 3 do s = s .. i end; repeat s = s .. "!" until #s > 4; message(s)`: "123!!",
		`local m = {__concat = function(a, b) return (type(a) == "table" and "T" or a) .. (type(b) == "table" and "T" or b) end}
			local o = setmetatable({}, m); message(o .. "x"); message("x" .. o); message("a" .. "b" .. o)`: "Tx;xT;abT",
		`local ok, err = pcall(function() return "a" .. {} end); message(err:match("concat"))`:                 "concat",
		`local f = function() return "a" .. "b" end; setfenv(f, {}); message(f())`:                             "ab",
		`message(("ab"):rep(3) .. ("x"):rep(0) .. ("x"):rep(-1))`:                                              "ababab",
		`message(string.format("%5.2f|%-4s|%03d|%q", 1.234, "a", 7, "b"))`:                                     ` 1.23|a   |007|"b"`,
		`message((("hello world"):gsub("o", "0")))`:                                                            "hell0 w0rld",
		`message((("hello"):gsub("(h)(e)", "%2%1")))`:                                                          "ehllo",
		`message((("a b"):gsub("%w", {a = "1", b = false})))`:                                                  "1 b",
		`message((("a b"):gsub("(%w)", function(c) if c == "a" then return c .. c end end)))`:                  "aa b",
		`local s, n = ("aaa"):gsub("a", "b", 2); message(s .. n)`:                                              "bba2",
		`message(table.concat({1, 2, 3}, ", ") .. table.concat({}, "x") .. table.concat({1, 2, 3}, "", 2, 3))`: "1, 2, 323",
		`message(("key=value"):match("=(%w+)") .. ("abc"):find("c"))`:                                          "value3",
		`message(loadstring("return 'a' .. 1")()); message(tostring(loadstring("return return")))`:             "a1;nil",
		`local n = 0; message(load(function() n = n + 1; return ({"return ", "'a'", " .. 'b'"})[n] end)())`:    "ab",
	} {
		expect(t, code, want)
	}
}

// TestHugeStringsAreRefused checks single instructions that would take a lot
// of memory or time.
func TestHugeStringsAreRefused(t *testing.T) {
	for _, code := range []string{
		`("x"):rep(1e9)`,
		`local s = "x"; for i = 1, 40 do s = s .. s end`,
		`local s = ("x"):rep(2e5); s = s .. s .. s .. s`,
		`local t = {}; for i = 1, 100 do t[i] = ("x"):rep(1e4) end; table.concat(t)`,
		`table.concat({1, 2, 3}, ("x"):rep(2e5))`,
		`("x"):rep(1e4):gsub(".", ("y"):rep(1e4))`,
		`("x"):rep(1e4):gsub(".", function() return ("y"):rep(1e4) end)`,
		`("x"):rep(1e4):gsub(".", {x = ("y"):rep(1e4)})`,
		`("x"):rep(1e5):find("y")`,
		`string.format("%999999d", 1)`,
		`string.format("%.999999f", 1)`,
		`string.format(("%s"):rep(100), unpack((function() local t = {}; for i = 1, 100 do t[i] = ("x"):rep(2e5) end; return t end)()))`,
		`loadstring("local s = 'x'; for i = 1, 40 do s = s .. s end")()`,
	} {
		began := time.Now()
		expect(t, `local ok, err = pcall(function() `+code+` end); message(tostring(ok) .. " " .. tostring(err):match("too long"))`, "false too long")
		if d := time.Since(began); d > time.Second {
			t.Errorf("%s took %v", code, d)
		}
	}
}

// liveHeap collects the garbage and returns what is left.
func liveHeap() uint64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// TestMemoryHogIsStopped fills the memory with allowed strings and tables.
func TestMemoryHogIsStopped(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(10)) // to measure less garbage
	for name, code := range map[string]string{
		"strings": `hog = {}; while true do hog[#hog + 1] = ("x"):rep(2e5) .. #hog end`,
		"tables":  `hog = {}; while true do hog = {hog, {}, {}, {}} end`,
		"tcopy":   `t = t or {}; for i = 1, 5e4 do t[i] = {} end; hog = {}; while true do hog[#hog + 1] = tcopy(t) end`,
		"stack": `t = t or {}; for i = 1, 5e4 do t[i] = {} end; local function f(...) return select("#", ...) end
			while true do f(tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t), tcopy(t)) end`,
		"slow":     `keep = keep or {}; for i = 1, 40 do keep[#keep + 1] = ("x"):rep(2e4) .. #keep end`,
		"emptied":  `keep = keep or {}; for i = 1, 4 do local t = {}; t[65000] = 1; t[65000] = nil; keep[#keep + 1] = t end`,
		"gfind":    `keep = keep or {}; for i = 1, 50 do local f, s = (("x"):rep(16000) .. i):sub(1, 16000):gfind("(.)"); keep[#keep + 1] = {f, s} end`,
		"parts":    `keep = keep or {}; for i = 1, 100 do keep[#keep + 1] = (("x"):rep(2e4) .. #keep):sub(1, 1000) end`,
		"prefix":   `keep = keep or {}; for i = 1, 10 do local big = ("x"):rep(2e5) .. #keep; keep[big:sub(1, 65)] = big; keep[#keep + 1] = big end`,
		"gmatch":   `keep = keep or {}; for i = 1, 100 do keep[#keep + 1] = (("x"):rep(16000) .. #keep):gmatch("(.)(.)") end`,
		"closures": `for i = 1, 3000 do local a, b, c = {}, {}, keep; keep = function() return a, b, c end end`,
		"code":     `keep = keep or {}; for i = 1, 20 do keep[#keep + 1] = loadstring("local a = 1; " .. ("a = a + 1; "):rep(2000)) end`,
		"arrays":   `hog = {}; while true do local t = {}; t[65000] = 1; hog[#hog + 1] = t end`,
		"pcall":    `hog = {}; while true do pcall(function() while true do hog[#hog + 1] = ("x"):rep(2e5) .. #hog end end) end`,
	} {
		t.Run(name, func(t *testing.T) {
			before := liveHeap()
			// Many calls, because one of them is short.
			e, log := start(t, "dm1", `pushcmd(function() message("alive") end, 0.5); function user.f() pushcmd(user.f); `+code+` end; pushcmd(user.f)`)
			peak := uint64(0)
			done := make(chan struct{})
			var wg sync.WaitGroup
			wg.Go(func() { // look inside of calls too
				sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
				for {
					select {
					case <-done:
						return
					case <-time.After(time.Millisecond):
						metrics.Read(sample)
						peak = max(peak, sample[0].Value.Uint64())
					}
				}
			})
			for i := 0; !e.stopped && i < 2000; i++ {
				e.Step()
			}
			close(done)
			wg.Wait()
			if !e.stopped {
				t.Fatalf("not stopped, log: %s", log)
			}
			if peak = max(peak, before) - before; peak > 6*memoryQuota { // with garbage and what a walk needs
				t.Errorf("used %d MB", peak>>20)
			}
			run(e, 1)
			if got := strings.Join(e.TakeMessages(), ";"); !strings.HasPrefix(got, "Scripts are stopped: ") {
				t.Errorf("messages %q", got)
			}
			t.Logf("%d MB at most, messages of the log: %d", peak>>20, strings.Count(log.String(), "\n"))
		})
	}
}

// TestDelayedFunctionsDoNotBlockTheWorld queues many of them for one tick.
func TestDelayedFunctionsDoNotBlockTheWorld(t *testing.T) {
	e, _ := start(t, "dm1", `n = 0; for i = 1, 5000 do pushcmd(function() for i = 1, 2000 do end; n = n + 1; if n ~= i then order = "wrong" end end) end
		user.report = function() if n < 5000 then pushcmd(user.report) else message(n .. (order or "")) end end; user.report()`)
	steps := 0
	for ; len(e.messages) == 0 && steps < 5000; steps++ {
		began := time.Now()
		e.Step()
		if d := time.Since(began); d > callTimeout {
			t.Fatalf("one step took %v", d)
		}
	}
	if got := strings.Join(e.TakeMessages(), ";"); got != "5000" || steps < 2 {
		t.Errorf("got %q in %d steps", got, steps)
	}
}

func TestEndlessScriptsAreStoppedForGood(t *testing.T) {
	e, _ := start(t, "dm1", `for i = 1, 10000 do pushcmd(function() while true do end end) end`)
	began := time.Now()
	run(e, 1)
	if d := time.Since(began); !e.stopped || d > 2*maxTimeouts*callTimeout {
		t.Errorf("stopped %v after %v", e.stopped, d)
	}
}

// TestBypasses checks the ways around the limits of strings.
func TestBypasses(t *testing.T) {
	double := `s = "x"; for i = 1, 19 do s = s .. s end; message(#s)`
	for name, code := range map[string]string{
		"on_select":  `service("msgbox", {text = "?", on_select = [[` + double + `]]})`,
		"loadstring": `loadstring([[` + double + `]])()`,
		"load":       `local n = 0; load(function() n = n + 1; if n == 1 then return [[` + double + `]] end end)()`,
		"on_destroy": `actor("wall_brick", 100, 100, {name = "w", on_destroy = [[` + double + `]]}); damage(1000, "w")`,
		"property":   `actor("wall_brick", 100, 100, {on_destroy = ("x"):rep(2e4)}); message(1)`,
		"properties": `local w = actor("wall_brick", 100, 100); for i = 1, 2000 do pset(w, "on_destroy", ("x"):rep(16000)) end; message(1)`,
		"players":    `for i = 1, 100 do service("ai") end; message(1)`,
	} {
		e, log := start(t, "dm1", `pushcmd(function() `+code+` end)`)
		run(e, 0.1)
		if got := strings.Join(e.TakeMessages(), ";"); strings.Trim(got, "?") != "" || !strings.Contains(log.String(), "too ") {
			t.Errorf("%s: messages %q, log %s", name, got, log)
		}
	}
	e, _ := start(t, "dm1", `service("msgbox", {text = "?", on_select = [[message("n" .. n)]]})`)
	if got := strings.Join(e.TakeMessages(), ";"); got != "?;n1" {
		t.Errorf("on_select does not work: %q", got)
	}
}

func TestGmatch(t *testing.T) {
	for code, want := range map[string]string{
		`for w in ("one two  three"):gmatch("%a+") do message(w) end`:                                             "one;two;three",
		`for k, v in ("a=1, b=2"):gmatch("(%w+)=(%w+)") do message(k .. v) end`:                                   "a1;b2",
		`for p in ("abc"):gmatch("()b") do message(p) end`:                                                        "2",
		`local n = 0; for _ in ("abc"):gmatch("") do n = n + 1 end; message(n)`:                                   "4",
		`local s = ""; for w in ("a,b,,c"):gmatch("[^,]*") do s = s .. "<" .. w .. ">" end; message(s:sub(1, 3))`: "<a>",
		`for w in ("aaa"):gmatch("^a") do message(w) end`:                                                         "a",
		`for w in ("aaa"):gmatch("b") do message(w) end; message("end")`:                                          "end",
	} {
		expect(t, code, want)
	}
}

// TestPartsOfStringsAreCopied keeps short parts of long texts.
func TestPartsOfStringsAreCopied(t *testing.T) {
	for _, code := range []string{
		`for i = 1, 1000 do keep[i] = (("x"):rep(16000) .. i):sub(1, 1) end`,
		`for i = 1, 1000 do keep[i] = (("x"):rep(16000) .. i):match("x") end`,
		`for i = 1, 1000 do keep[i] = (("x"):rep(16000) .. i):match("(x)") end`,
		`for i = 1, 1000 do keep[i] = select(3, (("x"):rep(16000) .. i):find("(x)")) end`,
		`for i = 1, 1000 do (("x"):rep(16000) .. i):gsub("x", function(c) keep[i] = c end, 1) end`,
		`local by = setmetatable({}, {__index = function(_, key) keep[#keep + 1] = key end})
			for i = 1, 1000 do (("x"):rep(16000) .. i):gsub("^(x)", by) end`,
		`local by = setmetatable({}, {__index = function(_, key) keep[#keep + 1] = key end})
			for i = 1, 1000 do (("x"):rep(16000) .. i):gsub("^x", by) end`,
		`for i = 1, 1000 do keep[i] = (("x"):rep(16000) .. i):gmatch("x")() end`,
	} {
		e, _ := start(t, "dm1", "keep = {}")
		before := liveHeap()
		if err := e.execute("test", code); err != nil {
			t.Fatal(err)
		}
		if grown := int64(liveHeap()) - int64(before); grown > 2<<20 {
			t.Errorf("%s keeps %d KB", code, grown>>10)
		}
		runtime.KeepAlive(e)
	}
}

// TestOthersDoNotStopAScript allocates a lot elsewhere during calls.
func TestOthersDoNotStopAScript(t *testing.T) {
	e, log := start(t, "dm1", `keep = {}; for i = 1, 100 do keep[i] = ("x"):rep(2e5) .. i end; function user.f() local t = {}; for i = 1, 2e4 do t[i] = {} end; n = (n or 0) + 1 end`)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		var others [][]byte
		for {
			select {
			case <-done:
				return
			default:
				others = append(others[max(0, len(others)-20):], make([]byte, 10<<20))
				others[len(others)-1][0] = 1
			}
		}
	})
	for range 30 {
		if err := e.execute("test", "user.f()"); err != nil {
			t.Error(err)
		}
	}
	close(done)
	wg.Wait()
	if e.stopped {
		t.Errorf("stopped because of others, log: %s", log)
	}
}

// TestEnginesHaveOwnQuotas keeps a lot of memory outside of an engine.
func TestEnginesHaveOwnQuotas(t *testing.T) {
	const keep = `keep = {}; for i = 1, 200 do keep[i] = ("x"):rep(2e5) .. i end` // 40 MB
	e, log := start(t, "dm1", keep+`; function user.f() local s = ""; for i = 1, 50 do s = ("x"):rep(2e5) .. i end; n = (n or 0) + 1; pushcmd(user.f) end; user.f()`)
	others := make([][]byte, 0, 6)
	for i := range 6 {
		b := make([]byte, 20<<20) // another match grows
		b[i] = 1
		others = append(others, b)
		another, _ := start(t, "dm1", keep)
		if another.stopped {
			t.Fatalf("engine %d is stopped", i)
		}
		run(e, 0.2)
	}
	if e.stopped {
		t.Errorf("stopped because of others, log: %s", log)
	}
	runtime.KeepAlive(others)
}

// TestSizeIsRight compares the estimate with the heap.
func TestSizeIsRight(t *testing.T) {
	for _, code := range []string{
		`for i = 1, 2e5 do keep[i] = {} end`,
		`for i = 1, 5e4 do keep[i] = i + 0.5 end`,
		`for i = 1, 1e5 do keep["key" .. i] = i end`,
		`for i = 1, 100 do keep[i] = ("x"):rep(1e5) .. i end`,
		`for i = 1, 5e4 do local a = i; keep[i] = function() a = a + 1 end end`,
		`local s = ("x"):rep(1e5); for i = 1, 6e4 do keep[i] = s end`, // one string
	} {
		e, _ := start(t, "dm1", "keep = {}")
		empty := e.size(1 << 40)
		before := liveHeap()
		f, err := e.load(code, "test")
		if err != nil {
			t.Fatal(err)
		}
		e.L.Push(f) // without a time limit
		e.L.Call(0, 0)
		after := liveHeap()
		real, got := float64(after)-float64(before), float64(e.size(1<<40)-empty)
		report := fmt.Sprintf("%s: %.1f MB, estimated %.1f MB", code, real/1e6, got/1e6)
		if t.Log(report); got < real*0.6 || got > real*2.5 {
			t.Error("wrong estimate, " + report)
		}
	}
}

func TestRareTimeoutsAreForgiven(t *testing.T) {
	e := &Engine{}
	now := time.Now()
	for i := range 100 {
		if now = now.Add(timeoutWindow / (maxTimeouts - 2)); e.tooSlow(now) {
			t.Fatalf("stopped after %d rare timeouts", i+1)
		}
	}
	for range maxTimeouts - 2 {
		e.tooSlow(now)
	}
	if !e.tooSlow(now) {
		t.Error("not stopped after many timeouts at once")
	}
}
