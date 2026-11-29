package commands

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/urfave/cli/v2"
)

var limitsCommand = &cli.Command{
	Name:  "limits",
	Usage: "Show the resource limits of the current workspace (or --workspace)",
	Flags: []cli.Flag{workspaceFlag},
	Action: func(c *cli.Context) error {
		workspaceID, err := resolveWorkspaceID(c)
		if err != nil {
			return err
		}
		client, err := requireAuth(c)
		if err != nil {
			return err
		}
		var limits map[string]interface{}
		if _, err := client.RequestInto("GET", "/v2/workspaces/"+url.PathEscape(workspaceID)+"/limits", nil, &limits); err != nil {
			return err
		}
		if isJSON(c) {
			return printJSON(limits)
		}
		label := workspaceID
		var workspace struct {
			Name string `json:"name"`
		}
		if _, err := client.RequestInto("GET", "/v2/workspaces/"+url.PathEscape(workspaceID), nil, &workspace); err == nil && workspace.Name != "" {
			label = workspace.Name
		}
		fmt.Print(limitsText(label, limits))
		return nil
	},
}

// limitsText is the limits as a table under a heading with the workspace: a
// "xxxLimit" and its "xxxUsed" make one row, "3 / 50", and other values are shown
// by themselves. Names are written as words and numbers with thousands separators.
func limitsText(workspace string, limits map[string]interface{}) string {
	if len(limits) == 0 {
		return fmt.Sprintf("Limits of workspace %s: none\n", workspace)
	}
	type row struct{ name, value string }
	var rows []row
	paired := map[string]bool{}
	keys := make([]string, 0, len(limits))
	for key := range limits {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if base, ok := strings.CutSuffix(key, "Limit"); ok {
			for _, used := range []string{base + "Used", base + "sUsed", strings.TrimSuffix(base, "s") + "Used"} {
				if value, found := limits[used]; found {
					paired[used] = true
					rows = append(rows, row{limitName(base), limitNumber(base, value) + " / " + limitNumber(base, limits[key])})
					paired[key] = true
					break
				}
			}
		}
	}
	for _, key := range keys {
		if !paired[key] {
			rows = append(rows, row{limitName(key), limitNumber(key, limits[key])})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	width := 0
	for _, r := range rows {
		width = max(width, len([]rune(r.name)))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Limits of workspace %s (used / limit):\n", workspace)
	for _, r := range rows {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, r.name, r.value)
	}
	return b.String()
}

// limitAcronyms are the words that are written in capitals.
var limitAcronyms = map[string]string{"ai": "AI", "api": "API", "dns": "DNS", "usd": "USD", "cpu": "CPU", "ram": "RAM", "url": "URL"}

// limitName turns "aiAgentTokens" into "AI agent tokens".
func limitName(key string) string {
	var words []string
	start := 0
	runes := []rune(key)
	for i := 1; i <= len(runes); i++ {
		if i == len(runes) || unicode.IsUpper(runes[i]) {
			words = append(words, strings.ToLower(string(runes[start:i])))
			start = i
		}
	}
	for i, word := range words {
		if acronym, ok := limitAcronyms[word]; ok {
			words[i] = acronym
		}
	}
	if len(words) == 0 {
		return key
	}
	if _, ok := limitAcronyms[strings.ToLower(words[0])]; !ok && words[0] != "" {
		words[0] = strings.ToUpper(words[0][:1]) + words[0][1:]
	}
	return strings.Join(words, " ")
}

// limitNumber is a value for people: whole numbers with thousands separators
// (5000000 is 5,000,000), at most two decimals, money with a $, a time as
// "2026-11-29 03:45 UTC".
func limitNumber(key string, value interface{}) string {
	switch v := value.(type) {
	case float64:
		text := groupDigits(strconv.FormatFloat(v, 'f', -1, 64))
		if i := strings.IndexByte(text, '.'); i >= 0 && len(text)-i-1 > 2 {
			text = groupDigits(strconv.FormatFloat(v, 'f', 2, 64))
		}
		if strings.HasSuffix(key, "Usd") {
			if !strings.Contains(text, ".") {
				text += ".00"
			} else if len(text)-strings.IndexByte(text, '.') == 2 {
				text += "0"
			}
			return "$" + text
		}
		return text
	case string:
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t.UTC().Format("2006-01-02 15:04 UTC")
		}
		return v
	case nil:
		return "-"
	case bool:
		return fmt.Sprint(v)
	}
	data, _ := json.Marshal(value)
	return string(data)
}

// groupDigits puts a comma every three digits of the whole part of a number.
func groupDigits(number string) string {
	whole, fraction, hasFraction := strings.Cut(number, ".")
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", whole[1:]
	}
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if hasFraction {
		return sign + whole + "." + fraction
	}
	return sign + whole
}
