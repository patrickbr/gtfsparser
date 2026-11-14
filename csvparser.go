// Copyright 2015 geOps
// Authors: patrick.brosi@geops.de
//
// Use of this source code is governed by a GPL v2
// license that can be found in the LICENSE file

package gtfsparser

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"io"
	"strings"
)

type HeaderIdx map[string]int

func (d HeaderIdx) GetFldId(key string, def int) (result int) {
	if v, ok := d[key]; ok {
		return v
	} else {
		return def
	}
}

// CsvParser is a wrapper around csv.Reader
type CsvParser struct {
	header      []string
	headeridx   HeaderIdx
	ret         map[string]string
	reader      *csv.Reader
	lines       *bufio.Reader
	feeder      *lineFeeder
	lineBuf     []byte
	Curline     int
	silentfail  bool
	assumeclean bool
	scanner     *bufio.Scanner
	record      []string
}

type lineFeeder struct {
	lines *bufio.Reader
	buf   []byte
	off   int
}

func (f *lineFeeder) Read(b []byte) (int, error) {
	if f.off == len(f.buf) {
		line, err := f.lines.ReadSlice('\n')
		if len(line) == 0 {
			return 0, err
		}
		// copy, line is only valid until the next read
		f.buf = append(f.buf[:0], line...)
		f.off = 0
	}

	n := copy(b, f.buf[f.off:])
	f.off += n
	return n, nil
}

// NewCsvParser creates a new CsvParser
func NewCsvParser(file io.Reader, silentfail bool, assumeclean bool) CsvParser {
	p := CsvParser{}
	p.assumeclean = assumeclean

	if p.assumeclean {
		p.scanner = bufio.NewScanner(file)
	} else {
		p.lines = bufio.NewReaderSize(file, 64*1024)
		p.feeder = &lineFeeder{lines: p.lines}
		reader := csv.NewReader(p.feeder)
		reader.TrimLeadingSpace = true
		reader.LazyQuotes = true
		reader.FieldsPerRecord = -1
		reader.ReuseRecord = true
		p.reader = reader
	}

	p.parseHeader()
	p.silentfail = silentfail

	return p
}

func (c *CsvParser) GetHeader() []string {
	return c.header
}

// ParseRecord reads a single line into a map
func (p *CsvParser) ParseRecord() map[string]string {
	l := p.ParseCsvLine()

	if l == nil {
		return nil
	}

	for i, e := range p.header {
		if i >= len(l) {
			p.ret[e] = ""
		} else {
			p.ret[e] = l[i]
		}
	}

	return p.ret
}

func (p *CsvParser) ParseCsvLine() []string {
	// TODO: this does not capture empty CSV lines and comments, as they are skipped
	// automatically by the CSV reader, and the internal line counter of the CSV reader
	// is not accessible.
	p.Curline++

	if p.assumeclean {
		have := p.scanner.Scan()

		if !have {
			return nil
		} else if p.scanner.Err() != nil {
			if p.silentfail {
				return nil
			} else {
				panic(p.scanner.Err())
			}
		}

		return p.splitClean(p.scanner.Text())
	}

	record, err := p.readRecord()

	// handle byte order marks
	if len(record) > 0 {
		a := len(record[0])
		// utf 8
		if a > 2 && record[0][0] == 239 && record[0][1] == 187 && record[0][2] == 191 {
			record[0] = record[0][3:]

			// utf 16 BE
		} else if a > 1 && record[0][0] == 254 && record[0][1] == 255 {
			record[0] = record[0][2:]

			// utf 16 LE
		} else if a > 1 && record[0][0] == 255 && record[0][1] == 254 {
			record[0] = record[0][2:]
		}
	}

	if err == io.EOF {
		return nil
	} else if err != nil {
		if p.silentfail {
			return nil
		} else {
			panic(err)
		}
	}

	// trim
	for i, r := range record {
		if len(record[i]) > 0 {
			record[i] = strings.TrimSpace(r)
		}
	}

	return record
}

// readRecord reads the next record
func (p *CsvParser) readRecord() ([]string, error) {
	for {
		// catch a single line
		line, err := p.readLine()

		if err != nil {
			return nil, err
		}

		// check if there is a quote anywhere
		if bytes.IndexByte(line, '"') >= 0 {
			// if yes, use the CSV parser for this line
			p.feeder.buf = append(p.feeder.buf[:0], line...)
			p.feeder.off = 0
			return p.reader.Read()
		}

		// strip line endings
		if n := len(line); n > 0 && line[n-1] == '\n' {
			line = line[:n-1]
		}
		if n := len(line); n > 0 && line[n-1] == '\r' {
			line = line[:n-1]
		}

		if len(line) == 0 {
			continue
		}

		// use the trivial split to get the fields
		return p.splitClean(string(line)), nil
	}
}

// read single line
func (p *CsvParser) readLine() ([]byte, error) {
	line, err := p.lines.ReadSlice('\n')

	if err == bufio.ErrBufferFull {
		// line longer than the buffer
		p.lineBuf = append(p.lineBuf[:0], line...)
		for err == bufio.ErrBufferFull {
			line, err = p.lines.ReadSlice('\n')
			p.lineBuf = append(p.lineBuf, line...)
		}
		line = p.lineBuf
	}

	if len(line) == 0 {
		if err == nil {
			err = io.EOF
		}
		return nil, err
	}

	if err != nil && err != io.EOF {
		return nil, err
	}

	return line, nil
}

func (p *CsvParser) splitClean(line string) []string {
	// assumes "clean" CSV which can be parse by simple splitting
	n := strings.Count(line, ",") + 1

	if cap(p.record) < n {
		p.record = make([]string, n)
	}
	rec := p.record[:n]

	for i := 0; i < n-1; i++ {
		j := strings.IndexByte(line, ',')
		rec[i] = line[:j]
		line = line[j+1:]
	}
	rec[n-1] = line

	return rec
}

func (p *CsvParser) parseHeader() {
	rec := p.ParseCsvLine()
	p.header = make([]string, len(rec))
	p.headeridx = make(HeaderIdx, len(rec))
	p.ret = make(map[string]string, len(rec))
	copy(p.header, rec)

	for i, header := range rec {
		header = strings.Trim(header, `"`)
		p.header[i] = header
		p.ret[header] = ""
		p.headeridx[header] = i
	}
}
