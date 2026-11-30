package sonar

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"unicode/utf8"
)

type Rule struct {
	Name                string
	DescriptionSections []struct{ Content string }
	HTMLDesc            string // older SonarQube versions
}

func (c *Client) Rule(ctx context.Context, key string) (Rule, error) {
	var r struct{ Rule Rule }
	err := c.get(ctx, "/api/rules/show", url.Values{"key": {key}}, &r)
	return r.Rule, err
}

// SourceLines reads only through the last requested line of the raw source.
func (c *Client) SourceLines(ctx context.Context, key string, first, last int) ([]string, error) {
	resp, err := c.getResponse(ctx, "/api/sources/raw", url.Values{"key": {key}})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var lines []string
	const maxLineBytes = 64 * 1024
	reader := bufio.NewReaderSize(resp.Body, maxLineBytes+2) // room for CRLF
	for n := 1; n <= last; n++ {
		chunk, err := reader.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			return nil, fmt.Errorf("read source lines: %w", err)
		}
		if n >= first && len(chunk) > 0 {
			line := bytes.TrimSuffix(bytes.TrimSuffix(chunk, []byte("\n")), []byte("\r"))
			if len(line) > maxLineBytes {
				end := maxLineBytes
				for end > maxLineBytes-utf8.UTFMax && !utf8.RuneStart(line[end]) {
					end--
				}
				lines = append(lines, string(line[:end])+"…")
			} else {
				lines = append(lines, string(line))
			}
		}
		// Drain the rest of this line without allocating or changing line numbers.
		for err == bufio.ErrBufferFull {
			_, err = reader.ReadSlice('\n')
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read source lines: %w", err)
		}
	}
	return lines, nil
}
