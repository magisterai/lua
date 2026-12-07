package library

import "io"

// text mode is how the C library of Windows reads and writes a file that was not opened as
// binary: each line end is two bytes in the file, a carriage return and a line feed, and one
// byte to the program. a byte of value 26 ends the file for a reader. a host says with
// Files.Text that the files it opens are such files, and LocalFiles says so on Windows.

// endOfText is the byte that ends a file read in text mode.
const endOfText = 26

// textReach is how far back a textSource remembers the carriage returns it dropped: more than
// a file's reader holds unread.
const textReach = 2 * bufferCapacity

// a textSource reads a file in text mode.
type textSource struct {
	raw io.Reader
	// held says the last byte read was a carriage return, kept back until what follows it is
	// known.
	held bool
	// ended says the byte that ends a text file was read, and failure is the error that ended
	// the reading.
	ended   bool
	failure error
	// delivered counts the bytes given out, and dropped the counts at which a carriage return
	// was left out, so that a position in what was given out can be turned back into one in
	// the file.
	delivered int64
	dropped   []int64
}

func (text *textSource) Read(buffer []byte) (int, error) {
	for {
		if text.ended {
			return 0, io.EOF
		}
		if text.failure != nil {
			failure := text.failure
			text.failure = nil
			return 0, failure
		}
		if len(buffer) < 2 {
			return 0, io.ErrShortBuffer
		}
		count := 0
		if text.held {
			buffer[0], count, text.held = '\r', 1, false
		}
		read, err := text.raw.Read(buffer[count:])
		count += read
		kept := 0
		for index := 0; index < count; index++ {
			switch character := buffer[index]; {
			case character == endOfText:
				text.ended, count = true, index
			case character == '\r' && index+1 < count && buffer[index+1] == '\n':
				text.dropped = append(text.dropped, text.delivered+int64(kept))
			case character == '\r' && index+1 == count && err == nil:
				text.held = true
			default:
				buffer[kept] = character
				kept++
			}
		}
		text.delivered += int64(kept)
		if first := 0; len(text.dropped) > 64 {
			for first < len(text.dropped) && text.dropped[first] < text.delivered-textReach {
				first++
			}
			text.dropped = text.dropped[first:]
		}
		if kept != 0 {
			text.failure = err
			return kept, nil
		}
		if err != nil {
			return 0, err
		}
	}
}

// rawLength is how many bytes of the file the last unread bytes given out were.
func (text *textSource) rawLength(unread int) int64 {
	length := int64(unread)
	for _, at := range text.dropped {
		if at >= text.delivered-int64(unread) {
			length++
		}
	}
	if text.held {
		length++
	}
	return length
}

// reset forgets what was read, for a file that is read next from another position.
func (text *textSource) reset() { *text = textSource{raw: text.raw} }

// a textSink writes a file in text mode. a carriage return is written before every line feed,
// one that already follows a carriage return too, as the C library does.
type textSink struct{ raw io.Writer }

func (sink textSink) Write(content []byte) (int, error) {
	ends := 0
	for _, character := range content {
		if character == '\n' {
			ends++
		}
	}
	if ends == 0 {
		return sink.raw.Write(content)
	}
	translated := make([]byte, 0, len(content)+ends)
	for _, character := range content {
		if character == '\n' {
			translated = append(translated, '\r')
		}
		translated = append(translated, character)
	}
	if _, err := sink.raw.Write(translated); err != nil {
		return 0, err
	}
	return len(content), nil
}

// Flush writes out what the writer below keeps, when it keeps anything.
func (sink textSink) Flush() error { return flushWriter(sink.raw) }

// flushWriter asks a writer that keeps output of its own to write it out.
func flushWriter(writer io.Writer) error {
	if kept, keeps := writer.(interface{ Flush() error }); keeps {
		return kept.Flush()
	}
	return nil
}
