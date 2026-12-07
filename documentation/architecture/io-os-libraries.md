# The io and os libraries

`library.IO(files)` and `library.OS(system)` are the two libraries through which a script reaches the machine.
Neither reaches it by itself: each is made from a value of the host's that says what there is to reach, and a
script gets nothing the host did not put there.

```go
environment, err := state.NewEnvironment(
    lua.Base, library.String,
    library.IO(library.LocalFiles()),      // this machine's files, terminal and shell
    library.OS(library.LocalSystem()),     // its clock, environment and files, and the way out
)
```

`LocalFiles` and `LocalSystem` are the whole machine, which is what a script run as a program expects. A host
that wants less starts from them and withholds, or fills in the fields itself:

```go
files := library.Files{
    Open:   func(name string, flag int) (library.File, error) { return sandbox.Open(name, flag) },
    Output: &transcript,
}
system := library.LocalSystem()
system.Execute, system.Exit, system.Remove, system.Rename = nil, nil, nil, nil
```

## What the host gives

`Files` is how a named file is opened, how a temporary one is made, how a command is run, and the three
standard files. A `File` is anything that reads, writes, seeks and closes, so an `*os.File` is one and so is a
file a host keeps in memory. A `Process` reads from or writes to a command and reports how it ended.

`System` is the clock, the time zone, the processor time, the environment, removing and renaming a file, a name
for a temporary file, running a command, and ending the program.

**A field left nil is a capability withheld**, and the function that needs it says so without reaching
anything. Opening a file reports `Permission denied` as a file the script may not open does; a standard file
that is missing reports `Bad file descriptor`; the rest raise `'popen' not supported`, in the reference's words
for a build without the function. `os.getenv` returns nil. What needs nothing of the machine always works:
`os.time` of a table, `os.date` of a given time, `os.difftime`, and `io.type`.

`library/io_test.go` and `library/os_test.go` run scripts over files, commands and a system that are the
test's own, and over none at all.

## Files

A file is a full [userdata](userdata.md) whose metatable is named `FILE*`, with `__gc` and `__close`, so a file
that is dropped or leaves a scope is closed. Each is charged about 8 KiB to the memory limit, which is what
bounds how many a script holds open. Closing the state closes every file, because closing runs the finalizers.

**Reading** goes through a buffer. A write or a seek gives back what was read ahead, so the file is where the
script believes it is. The formats are the reference's: a count, `n`, `l`, `L` and `a`, with or without the
`*` of earlier versions. A numeral is read as the reference reads one, a character at a time against what a
number may have next, and one longer than 200 characters is none. `io.lines` and `file:lines` take up to 250
formats, and an iterator that `io.lines` opened a file for closes it when the lines run out.

**Writing is buffered as the C library buffers it**, by the file's handle. A file a script opens keeps what is
written until 4,096 bytes of it wait, and `file:setvbuf` chooses otherwise: `no` writes at once, `line` writes
when a line ends, and `full` takes a size, honoured up to 4,096 because that much is what the memory limit was
charged. What waits is written when the script flushes, reads, seeks or closes, when the file is collected, and
when the state closes. A write that fails is therefore reported where the buffer is written: by `flush` or
`close` for a buffered file, by `write` for one that is not.

The standard files are not buffered until a script asks. `print` writes to the writer of `State.SetOutput` and
a host writes to its own output directly, so text that waited in `io.stdout` would come out of order.

**`os.exit` writes what open files hold** before it calls the host's `Exit`, as the exit of a C program does.
The io library keeps the open files of a state in the state's registry, which is where the os library finds
them: `State.Registry` is the table a state keeps for what its libraries share, and `debug.getregistry`
returns the same table to a script.

A file has only the side it was opened for. A write to a file opened for reading fails when it is made, with
`Bad file descriptor`, and not later when a buffer is written.

## Commands and contexts

A script that waits for a command does not outlast the [context](contexts.md) of the call it is in.

`System.Execute` is given that context, and returns when the command has ended or the context is done.
`LocalSystem` kills the shell.

A command of `io.popen` may be kept from one call to the next, so it is not tied to the call that started
it. It is stopped only while a call is waiting on it, in a read, a write or the wait that `close` makes, and
for that call's context: `Process.Stop` is then called, from another goroutine, and the read returns.
`LocalFiles` kills the shell and closes its end of the pipe.

Either way the script is not ended there. It gets what `os.execute` or `read` returns for a command that was
killed, and ends where it next runs.

## Errors

A failure of the system is not an error of the script: the function returns nil, a message and a number, as in
the reference. The message is the C library's (`No such file or directory`) and the number its `errno`, which
Go's own errors carry. An error of the host's that is no such failure gives its own text and zero.

## Dates

`os.date` formats in the C locale with every conversion of C99, among them the week-based year (`%G`, `%V`)
and the `E` and `O` modifiers, and refuses a conversion C does not have. `os.time` normalizes a table as
`mktime` does: month 14 is February of the next year, and the table's fields are rewritten. Local times are
in `System.Location`, which is UTC when the host names none.

## Differences from C Lua

- **`os.exit` closes the state when its second argument asks**, through `CallContext.CloseState`: the script
  stops there and nothing catches that, the variables the main thread holds to be closed are closed with no
  error, every finalizer runs, and then the host's `Exit` is called. A coroutine's variables are not closed,
  as in C Lua. Without the argument `Exit` is called at once, and an `Exit` of the host's that returns leaves
  the script running.
- **A pipe is closed as `pclose` closes it**: what the command has not yet said is left unread, so a command
  that goes on writing is ended by that, and one that never ends is not waited for.
- **`os.setlocale` knows the C locale only**, under the names `C`, `POSIX` and the empty string. Any other
  returns nil, and nothing depends on a locale.
- **`os.clock` of `LocalSystem` is the processor time of the host's process**, as C's `clock` is, on Unix
  systems. On Windows it is the time passed since the library was made.
- **`os.date("!%z")` is `+0000`.** C on some systems gives the local offset there.
- **`os.tmpname` makes the file**, as the reference does where it is built for POSIX.
- **A buffer is at most 4,096 bytes** whatever size `setvbuf` names.
- **`LocalFiles` and `LocalSystem` run commands with `/bin/sh`, and on Windows with `cmd`**, as C's `system`
  and `popen` do on each.
- **On Windows a failed system call is numbered and worded as C numbers and words it**, not as Go or the
  system does: a file that is not there is error 2, `No such file or directory`. A temporary file is removed
  when it is closed, since Windows does not remove a file that is open.
- **Text mode.** A host says with `Files.Text` that a file opened without `b`, and the pipe of a command,
  are in the text mode of the C library of Windows, and `LocalFiles` says so there: a line end is a carriage
  return and a line feed in the file and a line feed to the script, and a byte of value 26 ends a file that
  is read. The standard files are as the host gives them, and `LocalFiles` gives them in text mode there.
  The carriage returns left out are counted, so that `seek` and a write after a read find the place in the
  file that the script has reached.
- **A script's flush reaches the host's writer.** `io.flush` and `file:flush` write out what the file holds
  and then ask the writer the host gave, when it has a method `Flush`, to write out what it holds.
- **Stopping a command kills the shell alone.** What the shell started lives on until it ends by itself; a
  script does not wait for it.

## Verification

Ninety-six chunks about the two libraries are compared with C Lua 5.5.1 built for POSIX: every format of
`read`, each buffering mode seen through a second handle, the default files, pipes, the messages of every
argument error, and dates across the years where the week-based year and the calendar year differ.
`files.lua` of [C Lua's own tests](official-suite.md) finishes; it writes to `/dev/full`, a device of Linux
that the test's runner supplies.
