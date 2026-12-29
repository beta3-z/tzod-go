package script

import (
	"errors"
	"regexp"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// Scripts may come with maps from strangers. The interpreter can stop a script
// between two instructions, so nothing that one instruction does may take much
// memory. That is why strings are limited here, and all the memory is checked
// every few instructions, see memory.go.
const (
	callTimeout   = 200 * time.Millisecond // for one call of a script
	stepBudget    = 8 * time.Millisecond   // for starting delayed functions in one tick
	maxTimeouts   = 10                     // in the window, then the scripts are stopped
	timeoutWindow = time.Minute
	maxString     = 256 << 10    // bytes
	maxSubject    = 16 << 10     // bytes of a text to search with patterns
	maxProperty   = 16 << 10     // bytes of a text given to an object
	maxGiven      = 16 << 20     // bytes of all the texts given to objects of one map
	maxPlayers    = 64           // that scripts can add
	maxStack      = 1 << 17      // values
	memoryQuota   = 64 << 20     // bytes one engine may keep, or take in one call
	checkEvery    = 64           // instructions between checks of the memory
	concatMethod  = "\x00concat" // replaces the operator ".."
)

var (
	errMemory   = errors.New("scripts use too much memory")
	errTimeouts = errors.New("scripts are too slow")
)

func init() {
	// Assigning to a far index fills the table up to it in one instruction.
	lua.MaxArrayIndex = 1 << 16
}

// stop ends all scripts and frees their memory. The world goes on.
func (e *Engine) stop(reason error) {
	e.log.Error("scripts are stopped", "err", reason)
	e.stopped, e.frozen, e.queue = true, false, nil
	e.L.Close()
	e.L = lua.NewState(lua.Options{SkipOpenLibs: true})
	e.messages = nil
	e.message("Scripts are stopped: " + reason.Error())
}

// load compiles a script. All scripts must go through it.
func (e *Engine) load(code, name string) (*lua.LFunction, error) {
	chunk, err := parse.Parse(strings.NewReader(code), name)
	if err != nil {
		return nil, err
	}
	limitStmts(chunk)
	proto, err := lua.Compile(chunk, name)
	if err != nil {
		return nil, err
	}
	return e.L.NewFunctionFromProto(proto), nil
}

// limitLibraries replaces functions that could make huge strings.
func (e *Engine) limitLibraries() {
	str := e.L.GetGlobal(lua.StringLibName).(*lua.LTable)
	tab := e.L.GetGlobal(lua.TabLibName).(*lua.LTable)
	replace := func(lib *lua.LTable, name string, check func(L *lua.LState)) {
		original := lib.RawGetString(name).(*lua.LFunction).GFunction
		lib.RawSetString(name, e.L.NewFunction(func(L *lua.LState) int {
			check(L)
			return original(L)
		}))
	}
	replace(str, "rep", func(L *lua.LState) {
		if n := L.CheckInt(2); n > 0 && len(L.CheckString(1)) > maxString/n {
			tooLong(L)
		}
	})
	replace(str, "format", checkFormat)
	replace(str, "gsub", checkGsub)
	for _, name := range []string{"find", "match"} {
		replace(str, name, checkSubject)
	}
	for _, name := range []string{"find", "match", "sub"} {
		original := str.RawGetString(name).(*lua.LFunction).GFunction
		str.RawSetString(name, e.L.NewFunction(func(L *lua.LState) int {
			n := original(L)
			cloneStrings(L, L.GetTop()-n+1)
			return n
		}))
	}
	search := e.L.NewFunction(gmatch(str.RawGetString("find").(*lua.LFunction)))
	str.RawSetString("gmatch", search)
	str.RawSetString("gfind", search) // the old name
	replace(tab, "concat", checkTableConcat)
	str.RawSetString(concatMethod, e.L.NewFunction(concat))

	e.L.SetGlobal("loadstring", e.L.NewFunction(func(L *lua.LState) int {
		return e.pushLoaded(L, L.CheckString(1), L.OptString(2, "<string>"))
	}))
	e.L.SetGlobal("load", e.L.NewFunction(func(L *lua.LState) int {
		reader, name := L.CheckFunction(1), L.OptString(2, "?")
		var code strings.Builder
		for {
			L.Push(reader)
			L.Call(0, 1)
			part := lua.LVAsString(L.Get(-1))
			L.Pop(1)
			if part == "" {
				return e.pushLoaded(L, code.String(), name)
			}
			if code.Len()+len(part) > maxString {
				tooLong(L)
			}
			code.WriteString(part)
		}
	}))
}

func (e *Engine) pushLoaded(L *lua.LState, code, name string) int {
	f, err := e.load(code, name)
	if err != nil {
		L.Push(lua.LNil)
		L.Push(lua.LString(err.Error()))
		return 2
	}
	L.Push(f)
	return 1
}

// cloneStrings copies strings on the stack from the given place. A part of a
// string would keep the whole of it in the memory, and nobody could see that.
func cloneStrings(L *lua.LState, from int) {
	for i := from; i <= L.GetTop(); i++ {
		if s, ok := L.Get(i).(lua.LString); ok {
			L.Replace(i, lua.LString(strings.Clone(string(s))))
		}
	}
}

func tooLong(L *lua.LState) { L.RaiseError("the string is too long") }

func checkSubject(L *lua.LState) {
	if len(L.CheckString(1)) > maxSubject {
		tooLong(L)
	}
}

var wideFormat = regexp.MustCompile(`%[^a-zA-Z%]*[0-9]{3}`)

func checkFormat(L *lua.LState) {
	format := L.CheckString(1)
	if wideFormat.MatchString(format) {
		L.RaiseError("invalid format (width or precision too long)")
	}
	const number = 512 // is enough for any number with any allowed width
	longest := number
	for i := 2; i <= L.GetTop(); i++ {
		if s, ok := L.Get(i).(lua.LString); ok {
			// %q and %x make a text up to four times longer.
			longest = max(longest, 4*len(s))
		}
	}
	if len(format)+strings.Count(format, "%")*longest > 4*maxString {
		tooLong(L)
	}
}

// checkGsub limits the result: in advance if the replacement is a string, and
// on the go if it comes from a table or a function.
func checkGsub(L *lua.LState) {
	checkSubject(L)
	size := len(L.CheckString(1))
	add := func(n int) {
		if size += n; size > maxString {
			tooLong(L)
		}
	}
	switch by := L.Get(3).(type) {
	case lua.LString:
		add((size + 1) * len(by))
	case *lua.LTable:
		L.Replace(3, L.NewFunction(func(L *lua.LState) int {
			cloneStrings(L, 1) // __index may keep the key
			value := L.GetTable(by, L.Get(1))
			add(len(lua.LVAsString(value)))
			L.Push(value)
			return 1
		}))
	case *lua.LFunction:
		L.Replace(3, L.NewFunction(func(L *lua.LState) int {
			cloneStrings(L, 1)
			L.Insert(by, 1)
			L.Call(L.GetTop()-1, 1)
			add(len(lua.LVAsString(L.Get(-1))))
			return 1
		}))
	}
}

func checkTableConcat(L *lua.LState) {
	t, sep := L.CheckTable(1), L.OptString(2, "")
	size := 0
	for i := max(1, L.OptInt(3, 1)); i <= min(t.Len(), L.OptInt(4, t.Len())); i++ {
		if size += len(sep) + len(lua.LVAsString(t.RawGetInt(i))); size > maxString {
			tooLong(L)
		}
	}
}

// gmatch looks for the matches one by one. The original finds all of them at
// once and keeps them where their size is not seen.
func gmatch(find *lua.LFunction) lua.LGFunction {
	return func(L *lua.LState) int {
		checkSubject(L)
		text, pattern := L.CheckString(1), L.CheckString(2)
		at := 1
		next := func(L *lua.LState) int {
			if at > len(text)+1 {
				return 0
			}
			if pattern == "" {
				at++
				L.Push(lua.LString(""))
				return 1
			}
			L.SetTop(0)
			L.Push(find)
			L.Push(lua.LString(text))
			L.Push(lua.LString(pattern))
			L.Push(lua.LNumber(at))
			L.Call(3, lua.MultRet)
			from, ok := L.Get(1).(lua.LNumber)
			if !ok {
				at = len(text) + 2
				return 0
			}
			to := int(L.CheckNumber(2))
			at = max(to, int(from)) + 1
			if strings.HasPrefix(pattern, "^") {
				at = len(text) + 2
			}
			if captures := L.GetTop() - 2; captures > 0 {
				return captures
			}
			L.Push(lua.LString(strings.Clone(text[int(from)-1 : to])))
			return 1
		}
		// The texts are also given as upvalues to be counted.
		L.Push(L.NewClosure(next, lua.LString(text), lua.LString(pattern)))
		return 1
	}
}

// concat does what the operator ".." does. The first argument is not used.
func concat(L *lua.LState) int {
	right := L.Get(-1)
	for i := L.GetTop() - 1; i > 1; i-- {
		left := L.Get(i)
		if lua.LVCanConvToString(left) && lua.LVCanConvToString(right) {
			l, r := lua.LVAsString(left), lua.LVAsString(right)
			if len(l)+len(r) > maxString {
				tooLong(L)
			}
			right = lua.LString(l + r)
			continue
		}
		op := L.GetMetaField(left, "__concat")
		if op == lua.LNil {
			op = L.GetMetaField(right, "__concat")
		}
		if op == lua.LNil {
			L.RaiseError("cannot perform concat operation between %s and %s", left.Type(), right.Type())
		}
		L.Push(op)
		L.Push(left)
		L.Push(right)
		L.Call(2, 1)
		right = L.Get(-1)
		L.Pop(1)
	}
	L.Push(right)
	return 1
}

// limitStmts replaces operators ".." with calls of concat.
func limitStmts(list []ast.Stmt) {
	for _, s := range list {
		switch s := s.(type) {
		case *ast.AssignStmt:
			limitExprs(s.Lhs)
			limitExprs(s.Rhs)
		case *ast.LocalAssignStmt:
			limitExprs(s.Exprs)
		case *ast.FuncCallStmt:
			limitExpr(&s.Expr)
		case *ast.DoBlockStmt:
			limitStmts(s.Stmts)
		case *ast.WhileStmt:
			limitExpr(&s.Condition)
			limitStmts(s.Stmts)
		case *ast.RepeatStmt:
			limitExpr(&s.Condition)
			limitStmts(s.Stmts)
		case *ast.IfStmt:
			limitExpr(&s.Condition)
			limitStmts(s.Then)
			limitStmts(s.Else)
		case *ast.NumberForStmt:
			limitExpr(&s.Init)
			limitExpr(&s.Limit)
			limitExpr(&s.Step)
			limitStmts(s.Stmts)
		case *ast.GenericForStmt:
			limitExprs(s.Exprs)
			limitStmts(s.Stmts)
		case *ast.FuncDefStmt:
			limitStmts(s.Func.Stmts)
		case *ast.ReturnStmt:
			limitExprs(s.Exprs)
		}
	}
}

func limitExprs(list []ast.Expr) {
	for i := range list {
		limitExpr(&list[i])
	}
}

func limitExpr(p *ast.Expr) {
	switch x := (*p).(type) {
	case *ast.AttrGetExpr:
		limitExpr(&x.Object)
		limitExpr(&x.Key)
	case *ast.TableExpr:
		for _, f := range x.Fields {
			limitExpr(&f.Key)
			limitExpr(&f.Value)
		}
	case *ast.FuncCallExpr:
		limitExpr(&x.Func)
		limitExpr(&x.Receiver)
		limitExprs(x.Args)
	case *ast.LogicalOpExpr:
		limitExpr(&x.Lhs)
		limitExpr(&x.Rhs)
	case *ast.RelationalOpExpr:
		limitExpr(&x.Lhs)
		limitExpr(&x.Rhs)
	case *ast.ArithmeticOpExpr:
		limitExpr(&x.Lhs)
		limitExpr(&x.Rhs)
	case *ast.UnaryMinusOpExpr:
		limitExpr(&x.Expr)
	case *ast.UnaryNotOpExpr:
		limitExpr(&x.Expr)
	case *ast.UnaryLenOpExpr:
		limitExpr(&x.Expr)
	case *ast.FunctionExpr:
		limitStmts(x.Stmts)
	case *ast.StringConcatOpExpr:
		// "a..b..c" becomes one call: ("").concat(a, b, c).
		self := &ast.StringExpr{}
		call := &ast.FuncCallExpr{Receiver: self, Method: concatMethod, AdjustRet: true}
		var last ast.Expr = x
		for op := x; op != nil; op, _ = last.(*ast.StringConcatOpExpr) {
			call.Args = append(call.Args, op.Lhs)
			last = op.Rhs
		}
		call.Args = append(call.Args, last)
		limitExprs(call.Args)
		// Only one result of "..." or of a call takes part.
		switch last := last.(type) {
		case *ast.Comma3Expr:
			last.AdjustRet = true
		case *ast.FuncCallExpr:
			last.AdjustRet = true
		}
		for _, n := range []ast.PositionHolder{self, call} {
			n.SetLine(x.Line())
			n.SetLastLine(x.LastLine())
		}
		*p = call
	}
}
