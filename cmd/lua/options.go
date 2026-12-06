package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// options is what the command line asks for. the options of one letter are the reference's, and
// are read as it reads them. the options that are words are this command's own: the reference
// refuses every argument that begins with two dashes and goes on, so none of them changes what
// a command line the reference accepts means.
type options struct {
	programName string
	// script is the index of the script's name among the arguments, or 0 when there is none.
	script int
	// interactive, version and executes are -i, -v and -e. ignoreEnvironment is -E.
	interactive, version, executes, ignoreEnvironment bool

	timeout      time.Duration
	instructions uint64
	memory       uint64
	// libraries are the libraries the script is given, or nil for all of them.
	libraries []string
	// parseOnly and listing compile the scripts named and run nothing.
	parseOnly, listing bool
}

// usage is the reference's text, and ownUsage what this command adds to it.
const usage = `usage: %s [options] [script [args]]
Available options are:
  -e stat   execute string 'stat'
  -i        enter interactive mode after executing 'script'
  -l mod    require library 'mod' into global 'mod'
  -l g=mod  require library 'mod' into global 'g'
  -v        show version information
  -E        ignore environment variables
  -W        turn warnings on
  --        stop handling options
  -         stop handling options and execute stdin
`

const ownUsage = `Options of this implementation are:
  --timeout=5s          stop the script after this long
  --instructions=n      stop the script after n instructions
  --memory=64m          refuse the script memory beyond this many bytes
  --libraries=a,b       give the script only the libraries named
  --parse               check the syntax of the scripts and run nothing
  --list                list the instructions of the scripts and run nothing
`

// an optionError is an argument the command cannot act on.
type optionError struct {
	option string
	reason string
}

func (failure *optionError) Error() string {
	switch {
	case failure.reason != "":
		return "option '" + failure.option + "' " + failure.reason
	case strings.HasPrefix(failure.option, "-e") || strings.HasPrefix(failure.option, "-l"):
		return "'" + failure.option + "' needs argument"
	}
	return "unrecognized option '" + failure.option + "'"
}

func writeUsage(errors io.Writer, programName string, failure error) {
	fmt.Fprintf(errors, "%s: %s\n", programName, failure)
	fmt.Fprintf(errors, usage+ownUsage, programName)
}

// collectOptions reads the arguments up to the script's name. the options that run code, -e and
// -l, and -W, are acted on later and in their order, by runOptions.
func collectOptions(arguments []string) (options, error) {
	chosen := options{programName: "lua"}
	if len(arguments) == 0 {
		chosen.script = -1
		return chosen, nil
	}
	if arguments[0] != "" {
		chosen.programName = arguments[0]
	}
	for index := 1; index < len(arguments); index++ {
		argument := arguments[index]
		if !strings.HasPrefix(argument, "-") {
			chosen.script = index
			return chosen, nil
		}
		refused := &optionError{option: argument}
		letter, extra := byte(0), len(argument) > 2
		if len(argument) > 1 {
			letter = argument[1]
		}
		switch letter {
		case '-':
			if extra {
				if err := chosen.setWord(argument); err != nil {
					return chosen, err
				}
				continue
			}
			// a script's name, if there is one, comes after "--".
			if index+1 < len(arguments) {
				chosen.script = index + 1
			}
			return chosen, nil
		case 0:
			// the script's name is "-", which is standard input.
			chosen.script = index
			return chosen, nil
		case 'E':
			if extra {
				return chosen, refused
			}
			chosen.ignoreEnvironment = true
		case 'W':
			if extra {
				return chosen, refused
			}
		case 'i', 'v':
			if extra {
				return chosen, refused
			}
			// -i shows the version as -v does.
			chosen.interactive = chosen.interactive || letter == 'i'
			chosen.version = true
		case 'e', 'l':
			chosen.executes = chosen.executes || letter == 'e'
			if !extra {
				// the argument is the next one, which must not look like an option.
				index++
				if index == len(arguments) || strings.HasPrefix(arguments[index], "-") {
					return chosen, refused
				}
			}
		default:
			return chosen, refused
		}
	}
	return chosen, nil
}

// setWord reads one of this command's own options, which has the form --name or --name=value.
func (chosen *options) setWord(argument string) error {
	name, value, valued := strings.Cut(argument, "=")
	refused := &optionError{option: argument}
	var err error
	switch {
	case name == "--parse" && !valued:
		chosen.parseOnly = true
	case name == "--list" && !valued:
		chosen.listing = true
	case name == "--timeout" && valued:
		if chosen.timeout, err = time.ParseDuration(value); err != nil || chosen.timeout <= 0 {
			refused.reason = "needs a time such as 5s or 200ms"
			return refused
		}
	case name == "--instructions" && valued:
		if chosen.instructions, err = strconv.ParseUint(value, 10, 64); err != nil || chosen.instructions == 0 {
			refused.reason = "needs a count of instructions"
			return refused
		}
	case name == "--memory" && valued:
		if chosen.memory, err = parseBytes(value); err != nil || chosen.memory == 0 {
			refused.reason = "needs a number of bytes such as 1048576 or 64m"
			return refused
		}
	case name == "--libraries" && valued:
		chosen.libraries = []string{}
		for _, library := range strings.Split(value, ",") {
			if library = strings.TrimSpace(library); library != "" {
				chosen.libraries = append(chosen.libraries, library)
			}
		}
	default:
		return refused
	}
	return nil
}

// parseBytes reads a number of bytes, which may end in k, m or g for the powers of 1024.
func parseBytes(text string) (uint64, error) {
	shift := 0
	if text != "" {
		switch text[len(text)-1] {
		case 'k', 'K':
			shift = 10
		case 'm', 'M':
			shift = 20
		case 'g', 'G':
			shift = 30
		}
	}
	if shift != 0 {
		text = text[:len(text)-1]
	}
	number, err := strconv.ParseUint(text, 10, 64-shift)
	return number << shift, err
}
