package script

import (
	"strings"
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

// TestMemoryHogIsStopped fills the memory with allowed strings and tables.
func TestMemoryHogIsStopped(t *testing.T) {
	for name, code := range map[string]string{
		"strings": `hog = {}; while true do hog[#hog + 1] = ("x"):rep(2e5) .. #hog end`,
		"tables":  `hog = {}; while true do hog = {hog, {}, {}, {}} end`,
		"arrays":  `hog = {}; while true do local t = {}; t[65000] = 1; hog[#hog + 1] = t end`,
		"pcall":   `hog = {}; while true do pcall(function() while true do hog[#hog + 1] = ("x"):rep(2e5) .. #hog end end) end`,
	} {
		t.Run(name, func(t *testing.T) {
			before := heapSize()
			// Many calls, because one of them is short.
			e, log := start(t, "dm1", `pushcmd(function() message("alive") end, 0.5); function user.f() pushcmd(user.f); `+code+` end; pushcmd(user.f)`)
			peak := uint64(0)
			for i := 0; !e.stopped && i < 100; i++ {
				e.Step()
				peak = max(peak, heapSize())
			}
			if !e.stopped {
				t.Fatalf("not stopped, log: %s", log)
			}
			if peak = max(peak, before) - before; peak > memoryQuota*3/2 {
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
