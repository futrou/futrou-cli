package commands

import (
	"encoding/json"
	"fmt"
	"futrou-cli/src/utils"
	"io"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/urfave/cli/v2"
)

// logFlags are the shared flags for endpoints that return raw log streams
// with offset/limit/search/startAt/endAt query parameters.
var logFlags = []cli.Flag{
	&cli.IntFlag{Name: "offset", Usage: "Offset into the log stream"},
	&cli.IntFlag{Name: "limit", Usage: "Maximum number of log entries to return"},
	&cli.StringFlag{Name: "search", Usage: "Filter logs by search term"},
	&cli.StringFlag{Name: "start-at", Usage: "Only return logs at or after this time"},
	&cli.StringFlag{Name: "end-at", Usage: "Only return logs at or before this time"},
	&cli.BoolFlag{Name: "tail", Usage: "Show only the most recent log entries"},
	&cli.BoolFlag{Name: "live", Usage: "Keep streaming new log entries until interrupted"},
}

// logQuery builds the query parameters for logFlags (tail and live are
// handled by streamLogs).
func logQuery(c *cli.Context) url.Values {
	q := url.Values{}
	if c.IsSet("offset") {
		q.Set("offset", fmt.Sprintf("%d", c.Int("offset")))
	}
	if c.IsSet("limit") {
		q.Set("limit", fmt.Sprintf("%d", c.Int("limit")))
	}
	if v := c.String("search"); v != "" {
		q.Set("search", v)
	}
	if v := c.String("start-at"); v != "" {
		q.Set("startAt", v)
	}
	if v := c.String("end-at"); v != "" {
		q.Set("endAt", v)
	}
	return q
}

// isJSON returns true when --log-format json is set at any level of the context chain.
func isJSON(c *cli.Context) bool {
	if c == nil {
		return false
	}
	for _, ctx := range append([]*cli.Context{c}, c.Lineage()...) {
		if ctx.String("log-format") == "json" {
			return true
		}
	}
	return false
}

// printJSON prints v to stdout as indented JSON, and nothing else, so it can be piped.
func printJSON(v interface{}) error {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(out))
	return nil
}

func writeJSONError(w io.Writer, status int, body interface{}) {
	out, err := json.MarshalIndent(map[string]interface{}{
		"error":  body,
		"status": status,
	}, "", "  ")
	if err != nil {
		fmt.Fprintln(w, body)
		return
	}
	fmt.Fprintln(w, string(out))
}

// metricsAction returns the Action for "<resource> metrics <name|id>...", which
// prints GET <collection>/<id>/metrics of every resource named.
func metricsAction(label, collection string) cli.ActionFunc {
	return getEachAction(specFor(label, collection), "/metrics")
}

// logsMetricsFlag and wafMetricsFlag pick another metrics endpoint of a resource that has one.
var (
	logsMetricsFlag = &cli.BoolFlag{Name: "logs", Usage: "Show how many lines and bytes the logs take instead"}
	wafMetricsFlag  = &cli.BoolFlag{Name: "waf", Usage: "Show the metrics of the proxy's WAF instead"}
)

// metricsActionWith is metricsAction plus --logs (GET .../logs/metrics) and, when waf is set,
// --waf (GET .../waf/metrics) for the resources whose API has those endpoints.
func metricsActionWith(label, collection string, waf bool) cli.ActionFunc {
	spec := specFor(label, collection)
	plain, logs, wafMetrics := getEachAction(spec, "/metrics"), getEachAction(spec, "/logs/metrics"), getEachAction(spec, "/waf/metrics")
	return func(c *cli.Context) error {
		switch {
		case waf && c.Bool("waf"):
			return wafMetrics(c)
		case c.Bool("logs"):
			return logs(c)
		}
		return plain(c)
	}
}

// showAction returns the Action for "<resource> show <name|id>...", which prints
// GET <collection>/<id> of every resource named.
func showAction(label, collection string) cli.ActionFunc {
	return getEachAction(specFor(label, collection), "")
}

// getEachAction prints GET <collection>/<id><suffix>: the answer itself for one
// resource, a list of answers for several.
func getEachAction(spec refSpec, suffix string) cli.ActionFunc {
	return func(c *cli.Context) error {
		client, targets, err := targetsOf(c, spec)
		if err != nil {
			return err
		}
		verb := "Loading"
		if strings.HasSuffix(suffix, "metrics") {
			verb = "Loading metrics of"
		}
		spin := startProgress(c, workMessage(spec, verb, len(targets), 0, targets[0]))
		defer spin.done()
		out, err := each(targets, func(i int, t target) { spin.update(workMessage(spec, verb, len(targets), i, t)) }, func(t target) (interface{}, error) {
			var result interface{}
			_, err := client.RequestInto("GET", spec.collection+"/"+url.PathEscape(t.ID)+suffix, nil, &result)
			if err == nil && suffix == "" && spec.complete != nil {
				spec.complete(client, []interface{}{result})
			}
			return result, err
		})
		spin.done()
		if err != nil {
			return err
		}
		printResults := func() error {
			if isJSON(c) {
				if len(targets) == 1 {
					return printJSON(out.results[0])
				}
				return printJSON(out.results)
			}
			for i, result := range out.results {
				if i > 0 {
					fmt.Println()
				}
				if object, ok := result.(map[string]interface{}); ok && spec.tidy != nil {
					spec.tidy(object)
				}
				printDetails(result)
			}
			return nil
		}
		if len(out.failures) == 0 {
			return printResults()
		}
		if err := printResults(); err != nil {
			return err
		}
		return fmt.Errorf("%d of %d %s could not be read:\n  %s", len(out.failures), len(targets), spec.plural(len(targets)), strings.Join(out.failures, "\n  "))
	}
}

// rmAction returns the Action for "<resource> rm <name|id>...", which sends
// DELETE <collection>/<id> for every resource named.
func rmAction(label, collection string) cli.ActionFunc {
	spec := specFor(label, collection)
	return func(c *cli.Context) error {
		client, targets, err := targetsOf(c, spec)
		if err != nil {
			return err
		}
		spin := startProgress(c, workMessage(spec, "Deleting", len(targets), 0, targets[0]))
		defer spin.done()
		out, err := each(targets, func(i int, t target) { spin.update(workMessage(spec, "Deleting", len(targets), i, t)) }, func(t target) (interface{}, error) {
			_, err := client.RequestInto("DELETE", spec.collection+"/"+url.PathEscape(t.ID), nil, nil)
			return map[string]string{"id": t.ID, "status": "deleted"}, err
		})
		spin.done()
		if err != nil {
			return err
		}
		if len(targets) == 1 {
			if isJSON(c) {
				return printJSON(map[string]string{"status": "deleted"})
			}
			fmt.Printf("✓ %s deleted: %s\n", upperFirst(spec.label), targets[0])
			return nil
		}
		return reportEach(c, spec, "deleted", len(targets), out)
	}
}

// upperFirst upper-cases the first letter, so "network" reads "Network" while
// "DNS zone" stays as it is.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// printTable prints a slice of maps as an aligned table with the given columns.
// Headers are words in capitals (createdAt is CREATED AT), and cells are written
// for people (see tableCell). Rows are not padded after the last column.
func printTable(data interface{}, cols []string) {
	raw, err := json.Marshal(data)
	if err != nil {
		fmt.Println(data)
		return
	}

	var rows []map[string]interface{}
	if err := json.Unmarshal(raw, &rows); err != nil {
		// maybe it's wrapped in a data field
		var wrapped struct {
			Data []map[string]interface{} `json:"data"`
		}
		if err2 := json.Unmarshal(raw, &wrapped); err2 != nil || len(wrapped.Data) == 0 {
			fmt.Println(string(raw))
			return
		}
		rows = wrapped.Data
	}

	if len(rows) == 0 {
		fmt.Println("No results.")
		return
	}

	cols = idLast(cols)
	headers := make([]string, len(cols))
	widths := make([]int, len(cols))
	cells := make([][]string, len(rows))
	for i, col := range cols {
		headers[i] = tableHeader(col)
		widths[i] = utf8.RuneCountInString(headers[i])
	}
	for r, row := range rows {
		cells[r] = make([]string, len(cols))
		for i, col := range cols {
			cells[r][i] = tableCell(col, row)
			widths[i] = max(widths[i], utf8.RuneCountInString(cells[r][i]))
		}
	}
	line := func(values []string) {
		var b strings.Builder
		for i, v := range values {
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(v)
			if i < len(values)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(v)))
			}
		}
		fmt.Println(b.String())
	}
	line(headers)
	separator := make([]string, len(cols))
	for i := range cols {
		separator[i] = strings.Repeat("-", widths[i])
	}
	line(separator)
	for _, row := range cells {
		line(row)
	}
}

// tableAcronyms are written in capitals in a header.
var tableAcronyms = map[string]bool{"id": true, "ip": true, "ipv4": true, "ipv6": true, "dns": true, "ttl": true, "cpu": true, "ram": true, "api": true, "url": true, "tls": true}

// tableHeaders are headers that are not made from the field name.
var tableHeaders = map[string]string{"minMaxInstances": "INSTA", "mountList": "MOUNTS", "networkList": "NETWORKS"}

// tableHeader turns a field name into its header: createdAt is CREATED AT, regionId REGION ID.
func tableHeader(col string) string {
	if header, ok := tableHeaders[col]; ok {
		return header
	}
	var words []string
	start := 0
	runes := []rune(col)
	for i := 1; i <= len(runes); i++ {
		if i == len(runes) || unicode.IsUpper(runes[i]) {
			words = append(words, strings.ToUpper(string(runes[start:i])))
			start = i
		}
	}
	return strings.Join(words, " ")
}

// maxCell is the longest a cell is written; a longer value is cut with "…".
const maxCell = 48

// tableCell is the value of a column of a row for people: nothing is "-", a
// boolean "yes" or "no", whole numbers have no decimals, a time (a field ending in
// At) is "2026-11-28 12:11" in the local time zone, memory is in MB or GB, a
// storage size in GB, a file size in bytes with a unit, and a long value is cut.
func tableCell(col string, row map[string]interface{}) string {
	return cellText(col, row, true)
}

// cellText is tableCell; cut says whether a long value is shortened.
func cellText(col string, row map[string]interface{}, cut bool) string {
	shorten := func(text string) string {
		if col == "image" {
			text = shortenDigest(text)
		}
		if cut {
			return shortenText(text, columnLimit(col))
		}
		return text
	}
	value := row[col]
	switch v := value.(type) {
	case nil:
		return "-"
	case bool:
		if v {
			return "yes"
		}
		return "no"
	case float64:
		text := strconv.FormatFloat(v, 'f', -1, 64)
		switch {
		case col == "ram" && v >= 1024:
			return trimFloat(v/1024) + " GiB"
		case col == "ram":
			return text + " MiB"
		case col == "size" && isFileRow(row):
			return utils.HumanBytes(int64(v))
		case col == "size":
			return text + " GiB"
		}
		return text
	case string:
		if v == "" {
			return "-"
		}
		if strings.HasSuffix(col, "At") {
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				return t.Local().Format("2006-01-02 15:04")
			}
		}
		return shorten(v)
	case []interface{}, map[string]interface{}:
		data, _ := json.Marshal(v)
		return shorten(string(data))
	}
	return shorten(fmt.Sprint(value))
}

// isFileRow tells a file or website version, whose size is in bytes, from a
// storage, whose size is in GB.
func isFileRow(row map[string]interface{}) bool {
	for _, key := range []string{"path", "number", "files", "isDir"} {
		if _, ok := row[key]; ok {
			return true
		}
	}
	return false
}

func trimFloat(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// columnLimits are the columns that are cut shorter than maxCell.
var columnLimits = map[string]int{"image": 32}

func columnLimit(col string) int {
	if limit, ok := columnLimits[col]; ok {
		return limit
	}
	return maxCell
}

// shortenText cuts text longer than limit and ends it with "…".
func shortenText(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

// shortenDigest writes the digest of an image ("node:22@sha256:f92a4668ece0...") as
// its first seven characters, as `docker images` does.
func shortenDigest(image string) string {
	name, digest, ok := strings.Cut(image, "@sha256:")
	if !ok || len(digest) <= 7 {
		return image
	}
	return name + "@" + digest[:7]
}

// detailFirst are the fields a detail view starts with, in this order.
var detailFirst = []string{"name", "domain", "id", "image", "status", "type", "target", "port", "cpu", "ram", "size"}

// printDetails prints one resource as aligned "Name:  value" lines, like
// `docker inspect` made readable: fields without a value are left out, times and
// sizes are written for people, and a nested object is indented below its name.
func printDetails(value interface{}) {
	object, ok := value.(map[string]interface{})
	if !ok {
		data, _ := json.MarshalIndent(value, "", "  ")
		fmt.Println(string(data))
		return
	}
	fmt.Print(detailsText(object))
}

func detailsText(object map[string]interface{}) string {
	keys := make([]string, 0, len(object))
	for key, value := range object {
		if hasNoValue(value) || strings.HasSuffix(key, "Unix") {
			continue
		}
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := detailRank(keys[i]), detailRank(keys[j])
		if a != b {
			return a < b
		}
		return keys[i] < keys[j]
	})
	width := 0
	for _, key := range keys {
		width = max(width, utf8.RuneCountInString(detailLabel(key)))
	}
	var b strings.Builder
	for _, key := range keys {
		label := detailLabel(key) + ":"
		switch v := object[key].(type) {
		case map[string]interface{}:
			fmt.Fprintf(&b, "%s\n", label)
			names := make([]string, 0, len(v))
			inner := 0
			for name, item := range v {
				if !hasNoValue(item) {
					names = append(names, name)
					inner = max(inner, utf8.RuneCountInString(name))
				}
			}
			sort.Strings(names)
			for _, name := range names {
				text := cellText(name, v, false)
				if points, ok := v[name].([]interface{}); ok && len(points) > 0 {
					if _, series := points[0].(map[string]interface{}); series {
						text = fmt.Sprintf("%d points (--log-format json shows them)", len(points))
					}
				}
				fmt.Fprintf(&b, "  %-*s  %s\n", inner+1, name+":", text)
			}
		case []interface{}:
			parts := make([]string, len(v))
			for i, item := range v {
				if text, ok := item.(string); ok {
					parts[i] = text
				} else {
					data, _ := json.Marshal(item)
					parts[i] = string(data)
				}
			}
			fmt.Fprintf(&b, "%-*s  %s\n", width+1, label, strings.Join(parts, ", "))
		default:
			fmt.Fprintf(&b, "%-*s  %s\n", width+1, label, cellText(key, object, false))
		}
	}
	return b.String()
}

// hasNoValue is a field a detail view leaves out: null, empty text, an empty list or object.
func hasNoValue(value interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []interface{}:
		return len(v) == 0
	case map[string]interface{}:
		return len(v) == 0
	}
	return false
}

func detailRank(key string) int {
	for i, first := range detailFirst {
		if key == first {
			return i
		}
	}
	return len(detailFirst)
}

// detailLabel is a field name as a label: createdAt is "Created at", regionId "Region ID".
func detailLabel(key string) string {
	words := strings.Fields(strings.ToLower(tableHeader(key)))
	for i, word := range words {
		switch {
		case word == "ipv4" || word == "ipv6":
			words[i] = "IP" + "v" + word[len(word)-1:]
		case tableAcronyms[word]:
			words[i] = strings.ToUpper(word)
		}
	}
	if len(words) > 0 && !tableAcronyms[strings.ToLower(words[0])] {
		words[0] = upperFirst(words[0])
	}
	return strings.Join(words, " ")
}

// idLast moves the "id" column to the end: the name of a resource is what people
// read, and the ID is what they copy, so it sits at the right edge.
func idLast(cols []string) []string {
	ordered := make([]string, 0, len(cols))
	hasID := false
	for _, col := range cols {
		if col == "id" {
			hasID = true
			continue
		}
		ordered = append(ordered, col)
	}
	if hasID {
		ordered = append(ordered, "id")
	}
	return ordered
}
