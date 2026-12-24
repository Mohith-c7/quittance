package cases

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Limits of an upload. A file over a limit is refused whole; a long line is rejected on its own.
const (
	MaxUploadBytes     = 10 << 20
	MaxUploadLines     = 20_000
	MaxUploadLineBytes = 64 << 10 // without the line feed
)

var (
	ErrUploadTooLarge     = fmt.Errorf("cases: the file is larger than %d bytes", MaxUploadBytes)
	ErrUploadTooManyLines = fmt.Errorf("cases: the file has more than %d lines", MaxUploadLines)
)

// Upload is the result of reading a file of findings.
type Upload struct {
	SHA256   evidence.Digest // of the whole file
	Accepted []AcceptedLine
	Rejected []RejectedLine
}

// AcceptedLine is a line that states a finding about a host name of the organisation. Line numbers start at 1.
type AcceptedLine struct {
	Line    int
	Finding Finding
}

// RejectedLine is a line that was not accepted.
type RejectedLine struct {
	Line   int
	Reason Reason
}

// nucleiResult has the members of output.ResultEvent that are looked at. Everything else, which includes the raw
// request and response, is skipped by the decoder and exists nowhere outside the read buffer.
type nucleiResult struct {
	TemplateID string `json:"template-id"`
	Info       struct {
		Name     string `json:"name"`
		Severity string `json:"severity"`
	} `json:"info"`
	Type          string `json:"type"`
	Host          string `json:"host"`
	URL           string `json:"url"`
	MatchedAt     string `json:"matched-at"`
	Timestamp     string `json:"timestamp"`
	MatcherStatus *bool  `json:"matcher-status"`
}

// byteOrderMark is what some Windows tools put at the start of a file in UTF-8.
var byteOrderMark = []byte("\ufeff")

// ReadNuclei reads the JSONL output of nuclei. Each line is accepted or rejected on its own; blank lines are
// skipped. domains are the organisation's domains in normal form. An error means that the whole file is refused.
// Neither an error, unless it comes from r itself, nor a reason contains anything from the file. The work ends with
// ctx: a full file can take seconds, also after its last byte has arrived.
func ReadNuclei(ctx context.Context, r io.Reader, domains []string) (*Upload, error) {
	hash := sha256.New()
	// One byte over the limit is enough to notice, and a line that fills the buffer is too long.
	in := bufio.NewReaderSize(io.TeeReader(io.LimitReader(r, MaxUploadBytes+1), hash), MaxUploadLineBytes+1)
	upload, total := &Upload{}, 0
	// The mark is not part of the first line, but it is part of the file, its size and its digest.
	start, err := in.Peek(len(byteOrderMark))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("cases: read findings: %w", err)
	}
	if bytes.Equal(start, byteOrderMark) {
		if total, err = in.Discard(len(byteOrderMark)); err != nil {
			return nil, fmt.Errorf("cases: read findings: %w", err)
		}
	}
	for number := 1; ; number++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("cases: read findings: %w", err)
		}
		line, size, err := readLine(in)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("cases: read findings: %w", err)
		}
		if total += size; total > MaxUploadBytes {
			return nil, ErrUploadTooLarge
		}
		if size > 0 && number > MaxUploadLines {
			return nil, ErrUploadTooManyLines
		}
		if size > MaxUploadLineBytes && line == nil {
			upload.Rejected = append(upload.Rejected, RejectedLine{number, ReasonLineTooLong})
		} else if len(bytes.TrimSpace(line)) > 0 {
			if finding, reason := parseNuclei(line, domains); reason != "" {
				upload.Rejected = append(upload.Rejected, RejectedLine{number, reason})
			} else {
				upload.Accepted = append(upload.Accepted, AcceptedLine{number, finding})
			}
		}
		if err != nil {
			upload.SHA256 = evidence.Digest(hash.Sum(nil))
			return upload, nil
		}
	}
}

// readLine returns the next line, which is valid until the next call, and the number of bytes read for it. The line
// is nil if it does not fit the buffer; then it was skipped without being kept. The error is io.EOF at the end of
// the file, also together with a last line.
func readLine(in *bufio.Reader) (line []byte, size int, err error) {
	line, err = in.ReadSlice('\n')
	size = len(line)
	if !errors.Is(err, bufio.ErrBufferFull) {
		return bytes.TrimSuffix(line, []byte("\n")), size, err
	}
	for errors.Is(err, bufio.ErrBufferFull) {
		line, err = in.ReadSlice('\n')
		size += len(line)
	}
	return nil, size, err
}

func parseNuclei(line []byte, domains []string) (Finding, Reason) {
	var result nucleiResult
	// Errors of the decoder can quote the line. A null would decode as an empty result.
	if bytes.TrimSpace(line)[0] != '{' || jsonv2.Unmarshal(line, &result) != nil {
		return Finding{}, ReasonInvalidJSON
	}
	if result.MatcherStatus != nil && !*result.MatcherStatus {
		return Finding{}, ReasonNotAMatch
	}
	where := result.MatchedAt
	for _, other := range []string{result.Host, result.URL} {
		if where == "" {
			where = other
		}
	}
	target, location, reason := NormaliseTarget(where, domains)
	if reason != "" {
		return Finding{}, reason
	}
	if result.MatchedAt == "" {
		location = Location{} // The scanned host is not a place of a match.
	}
	return Finding{
		Source:       SourceNuclei,
		SourceRuleID: cleanText(result.TemplateID),
		Title:        cleanText(result.Info.Name),
		Severity:     ParseSeverity(result.Info.Severity),
		Target:       target,
		MatchedAt:    location,
		ObservedAt:   parseTime(result.Timestamp),
		Type:         cleanText(result.Type),
	}, ""
}

// parseTime returns the zero time for a value that is not a time: it is a claim that nothing relies on, and no
// reason to lose the finding.
func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if t = t.UTC(); err != nil || t.Year() < 1 || t.Year() > 9999 {
		return time.Time{}
	}
	return t
}

// LimitHostnames rejects the accepted lines that would create more than allowed new host names. known reports
// whether the organisation has a host name already. Lines keep their order, and the first ones win.
func (u *Upload) LimitHostnames(known func(hostname string) bool, allowed int) {
	created := map[string]bool{}
	var accepted []AcceptedLine
	for _, a := range u.Accepted {
		hostname := a.Finding.Target.Hostname
		if !created[hostname] && !known(hostname) {
			if len(created) >= allowed {
				u.Rejected = append(u.Rejected, RejectedLine{a.Line, ReasonHostnameQuotaExceeded})
				continue
			}
			created[hostname] = true
		}
		accepted = append(accepted, a)
	}
	u.Accepted = accepted
	slices.SortFunc(u.Rejected, func(a, b RejectedLine) int { return cmp.Compare(a.Line, b.Line) })
}
