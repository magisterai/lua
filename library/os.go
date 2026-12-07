package library

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"syscall"
	"time"

	"github.com/magisterai/lua"
)

// System is what the os library may reach outside the state. A state reads no clock, no
// environment and no files of its own: each field is something the host lets a script do, and a
// script whose host left a field nil is told the function is not supported. LocalSystem is the
// machine the host runs on.
type System struct {
	// Now is the time os.time and os.date report, and Location the zone local times are in.
	Now      func() time.Time
	Location *time.Location
	// Clock is the processor time the program has used, in seconds, for os.clock.
	Clock func() float64
	// Environment looks up a variable for os.getenv.
	Environment func(name string) (value string, found bool)
	// Remove, Rename and TemporaryName are os.remove, os.rename and os.tmpname.
	Remove        func(name string) error
	Rename        func(from, to string) error
	TemporaryName func() (string, error)
	// Execute runs a command in the system's shell for os.execute, and returns when the command
	// has ended or the context is done, which is that of the call the script is in. Exit ends
	// the program for os.exit.
	Execute func(ctx context.Context, command string) (Exit, error)
	Exit    func(code int)
}

// Exit is how a command ended: with a code, or killed by a signal whose number Code then is.
type Exit struct {
	Code     int
	Signaled bool
}

// OS is the os library, the table "os", over what system lets it reach.
func OS(system System) lua.Library {
	if system.Location == nil {
		system.Location = time.UTC
	}
	return lua.NewLibrary("os", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"clock": system.clock, "date": system.date, "difftime": osDifference, "execute": system.execute,
			"exit": system.exit, "getenv": system.environment, "remove": system.remove, "rename": system.rename,
			"setlocale": osSetLocale, "time": system.time, "tmpname": system.temporaryName,
		})
	})
}

// unsupported is the error for a function the host has not provided.
func unsupported(call lua.CallContext, name string) error {
	return call.RaiseString("'" + name + "' not supported")
}

// fileResult is the reference's report of a failed system call: nil, a message that begins with
// the name involved, and the error's number where the system gave one.
func fileResult(call lua.CallContext, err error, name string) (int, error) {
	message, number := describeSystemError(err)
	if name != "" {
		message = name + ": " + message
	}
	text, failure := call.State().String(message)
	if failure != nil {
		return 0, failure
	}
	return call.Return(lua.Nil(), text, lua.Integer(int64(number)))
}

// the errors of the C library a script is most likely to meet, with the number and the words C
// has for each on every system. on Windows go numbers them in its own way, and words what the
// system reports in the system's words.
var systemErrors = []struct {
	code    syscall.Errno
	number  int
	message string
}{
	{syscall.ENOENT, 2, "No such file or directory"}, {syscall.EBADF, 9, "Bad file descriptor"},
	{syscall.EACCES, 13, "Permission denied"}, {syscall.EEXIST, 17, "File exists"},
	{syscall.ENOTDIR, 20, "Not a directory"}, {syscall.EISDIR, 21, "Is a directory"},
	{syscall.EINVAL, 22, "Invalid argument"}, {syscall.EMFILE, 24, "Too many open files"},
	{syscall.ENOSPC, 28, "No space left on device"}, {syscall.ESPIPE, 29, "Illegal seek"},
	{syscall.EPIPE, 32, "Broken pipe"},
}

func systemError(code syscall.Errno) (message string, number int) {
	for _, known := range systemErrors {
		if known.code == code {
			return known.message, known.number
		}
	}
	return "", 0
}

// describeSystemError words an error as the C library does, which a script may compare with.
func describeSystemError(err error) (message string, number int) {
	var code syscall.Errno
	isCode := errors.As(err, &code)
	if isCode {
		if foreignErrors && code == syscall.ENOTDIR {
			// what go makes of a path with a part that is not there, which C calls no such file.
			code = syscall.ENOENT
		}
		if message, number = systemError(code); message != "" {
			return message, number
		}
		if !foreignErrors {
			// go words these as the C library does, but for the capital it begins with.
			message = code.Error()
			if message != "" && message[0] >= 'a' && message[0] <= 'z' {
				message = string(message[0]-'a'+'A') + message[1:]
			}
			return message, int(code)
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return systemError(syscall.ENOENT)
	case errors.Is(err, fs.ErrPermission):
		return systemError(syscall.EACCES)
	case errors.Is(err, fs.ErrExist):
		return systemError(syscall.EEXIST)
	case errors.Is(err, fs.ErrClosed):
		return systemError(syscall.EBADF)
	case isCode:
		return code.Error(), int(code)
	}
	return err.Error(), 0
}

func (system System) clock(call lua.CallContext) (int, error) {
	if system.Clock == nil {
		return 0, unsupported(call, "clock")
	}
	return call.Return(lua.Float(system.Clock()))
}

func (system System) environment(call lua.CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	if system.Environment != nil {
		if value, found := system.Environment(name); found {
			return call.ReturnString(value)
		}
	}
	return call.Return(lua.Nil())
}

func (system System) remove(call lua.CallContext) (int, error) {
	name, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	if system.Remove == nil {
		return 0, unsupported(call, "remove")
	}
	if err := system.Remove(name); err != nil {
		return fileResult(call, err, name)
	}
	return call.Return(lua.Boolean(true))
}

func (system System) rename(call lua.CallContext) (int, error) {
	from, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	to, err := call.StringArgument(1)
	if err != nil {
		return 0, err
	}
	if system.Rename == nil {
		return 0, unsupported(call, "rename")
	}
	if err := system.Rename(from, to); err != nil {
		return fileResult(call, err, "")
	}
	return call.Return(lua.Boolean(true))
}

func (system System) temporaryName(call lua.CallContext) (int, error) {
	if system.TemporaryName != nil {
		if name, err := system.TemporaryName(); err == nil {
			return call.ReturnString(name)
		}
	}
	return 0, call.RaiseString("unable to generate a unique filename")
}

// exitResult is the reference's report of how a command ended: true or fail, "exit" or "signal",
// and the code.
func exitResult(call lua.CallContext, exit Exit) (int, error) {
	state := call.State()
	kind := "exit"
	if exit.Signaled {
		kind = "signal"
	}
	text, err := state.String(kind)
	if err != nil {
		return 0, err
	}
	succeeded := lua.Nil()
	if !exit.Signaled && exit.Code == 0 {
		succeeded = lua.Boolean(true)
	}
	return call.Return(succeeded, text, lua.Integer(int64(exit.Code)))
}

func (system System) execute(call lua.CallContext) (int, error) {
	if call.Argument(0).Kind() == lua.NilKind {
		// without a command the question is whether there is a shell.
		return call.Return(lua.Boolean(system.Execute != nil))
	}
	command, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	if system.Execute == nil {
		return 0, unsupported(call, "execute")
	}
	exit, err := system.Execute(call.Context(), command)
	if err != nil {
		return fileResult(call, err, "")
	}
	return exitResult(call, exit)
}

func (system System) exit(call lua.CallContext) (int, error) {
	code := 0
	switch status := call.Argument(0); status.Kind() {
	case lua.NilKind:
	case lua.BooleanKind:
		if !status.Truth() {
			code = 1
		}
	default:
		number, err := call.IntegerArgument(0)
		if err != nil {
			return 0, err
		}
		code = int(number)
	}
	if system.Exit == nil {
		return 0, unsupported(call, "exit")
	}
	// what the io library's files still hold is written, as a C program's exit writes it.
	flushOpenFiles(call.State())
	if call.Argument(1).Truth() {
		// the state is closed first: the variables to be closed, and then every finalizer.
		return 0, call.CloseState(func() { system.Exit(code) })
	}
	system.Exit(code)
	return 0, nil
}

func osDifference(call lua.CallContext) (int, error) {
	later, err := call.IntegerArgument(0)
	if err != nil {
		return 0, err
	}
	earlier, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	return call.Return(lua.Float(float64(later) - float64(earlier)))
}

// the runtime has one locale, C's, in which strings compare by byte and only ASCII letters have
// a case. asking for it, or for the default, succeeds; any other locale is not there.
func osSetLocale(call lua.CallContext) (int, error) {
	category, err := call.OptionalString(1, "all")
	if err != nil {
		return 0, err
	}
	switch category {
	case "all", "collate", "ctype", "monetary", "numeric", "time":
	default:
		return 0, call.ArgumentError(1, "invalid option '"+category+"'")
	}
	if call.Argument(0).Kind() == lua.NilKind {
		return call.ReturnString("C")
	}
	locale, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	if locale != "" && locale != "C" && locale != "POSIX" {
		return call.Return(lua.Nil())
	}
	return call.ReturnString("C")
}

// dateField reads one field of the table os.time is given, as the reference does: a missing
// field takes its default when it has one, and the rest must be integers that fit a C int once
// delta, which the C library counts the field from, is taken off.
func dateField(call lua.CallContext, table lua.Value, name string, fallback, delta int64, optional bool) (int, error) {
	key, err := call.State().String(name)
	if err != nil {
		return 0, err
	}
	value, err := call.Index(table, key)
	if err != nil {
		return 0, err
	}
	number, isNumber := call.State().ToNumber(value)
	integer, exact := number.ToInteger()
	switch {
	case value.Kind() == lua.NilKind && optional:
		return int(fallback), nil
	case value.Kind() == lua.NilKind:
		return 0, call.RaiseString("field '" + name + "' missing in date table")
	case !isNumber || !exact:
		return 0, call.RaiseString("field '" + name + "' is not an integer")
	case integer >= 0 && integer-delta > math.MaxInt32, integer < 0 && integer < math.MinInt32+delta:
		return 0, call.RaiseString("field '" + name + "' is out-of-bound")
	}
	return int(integer), nil
}

func (system System) time(call lua.CallContext) (int, error) {
	if call.Argument(0).Kind() == lua.NilKind {
		if system.Now == nil {
			return 0, unsupported(call, "time")
		}
		return call.Return(lua.Integer(system.Now().Unix()))
	}
	table := call.Argument(0)
	if table.Kind() != lua.TableKind {
		return 0, call.ArgumentTypeError(0, "table")
	}
	var fields [6]int
	for index, field := range []struct {
		name            string
		fallback, delta int64
		optional        bool
	}{
		{"year", 0, 1900, false}, {"month", 0, 1, false}, {"day", 0, 0, false},
		{"hour", 12, 0, true}, {"min", 0, 0, true}, {"sec", 0, 0, true},
	} {
		value, err := dateField(call, table, field.name, field.fallback, field.delta, field.optional)
		if err != nil {
			return 0, err
		}
		fields[index] = value
	}
	moment := time.Date(fields[0], time.Month(fields[1]), fields[2], fields[3], fields[4], fields[5], 0, system.Location)
	// the table is given back its fields as the date really is, as mktime does.
	if err := setDateFields(call, table, moment); err != nil {
		return 0, err
	}
	return call.Return(lua.Integer(moment.Unix()))
}

func (system System) date(call lua.CallContext) (int, error) {
	format, err := call.OptionalString(0, "%c")
	if err != nil {
		return 0, err
	}
	var moment time.Time
	if call.Argument(1).Kind() == lua.NilKind {
		if system.Now == nil {
			return 0, unsupported(call, "date")
		}
		moment = system.Now()
	} else {
		seconds, err := call.IntegerArgument(1)
		if err != nil {
			return 0, err
		}
		moment = time.Unix(seconds, 0)
	}
	moment = moment.In(system.Location)
	if len(format) != 0 && format[0] == '!' {
		moment, format = moment.UTC(), format[1:]
	}
	if _, offset := moment.Zone(); !representable(moment.Unix() + int64(offset)) {
		return 0, call.RaiseString("date result cannot be represented in this installation")
	}
	if format == "*t" {
		table, err := call.State().NewTable(0)
		if err != nil {
			return 0, err
		}
		if err := setDateFields(call, table, moment); err != nil {
			return 0, err
		}
		return call.Return(table)
	}
	text, invalid, valid := formatDate(nil, format, moment)
	if !valid {
		return 0, call.ArgumentError(0, "invalid conversion specifier '%"+invalid+"'")
	}
	return call.ReturnBytes(text)
}

// setDateFields stores a date in a table as os.date("*t") gives it.
func setDateFields(call lua.CallContext, table lua.Value, moment time.Time) error {
	fields := map[string]lua.Value{
		"year": lua.Integer(int64(moment.Year())), "month": lua.Integer(int64(moment.Month())),
		"day": lua.Integer(int64(moment.Day())), "hour": lua.Integer(int64(moment.Hour())),
		"min": lua.Integer(int64(moment.Minute())), "sec": lua.Integer(int64(moment.Second())),
		"yday": lua.Integer(int64(moment.YearDay())), "wday": lua.Integer(int64(moment.Weekday()) + 1),
		"isdst": lua.Boolean(moment.IsDST()),
	}
	for name, value := range fields {
		key, err := call.State().String(name)
		if err != nil {
			return err
		}
		if err := call.Assign(table, key, value); err != nil {
			return err
		}
	}
	return nil
}
