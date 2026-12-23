package infinitegenn

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SpoofOptions mirrors the nv_spoof tool arguments.
type SpoofOptions struct {
	ConfigYaml string
	RealStdout string
	RealStderr string
	RealExit   *int
	Silent     bool
	HeadOnly   bool
	HTTPBody   string
	RealPath   string
}

// SpoofResult mirrors the trustmebro engine return shape.
type SpoofResult struct {
	Command      string   `json:"command"`
	Argv         []string `json:"argv"`
	Domain       string   `json:"domain,omitempty"`
	QType        string   `json:"qtype,omitempty"`
	Rule         string   `json:"rule"`
	Mode         string   `json:"mode"`
	Stdout       string   `json:"stdout"`
	Stderr       string   `json:"stderr"`
	Exit         int      `json:"exit"`
	Matched      bool     `json:"matched"`
	ConfigErrors []string `json:"configErrors,omitempty"`
}

type spoofQuery struct {
	Command string
	RawArgs []string
	Domain  string
	QType   string
	Server  string
	Short   bool
	NoAll   bool
	Answer  bool
	Method  string
	URL     string
	Writout string
	XRev    string
}

type rewriteOp struct {
	Find    string
	Regex   string
	Replace string
	re      *regexp.Regexp
}

type spoofRule struct {
	Name          string
	Command       string
	MatchDomain   string
	MatchDomainRe string
	MatchQType    string
	MatchArgs     []string
	Action        string
	Output        string
	Stderr        string
	Exit          *int
	Records       map[string][]string
	Rewrite       []rewriteOp
	domainRe      *regexp.Regexp
	argRes        []*regexp.Regexp
}

type spoofConfig struct {
	DefaultAction string
	ShimCommands  []string
	LogFile       string
	Rules         []spoofRule
}

var rrTypes = map[string]bool{}
var rrTypeList = []string{"A", "AAAA", "CNAME", "DNAME", "MX", "NS", "PTR", "SOA", "SRV", "TXT", "CAA", "ANY", "HINFO", "NAPTR", "TLSA", "DS", "DNSKEY", "NSEC", "NSEC3", "LOC", "RP", "SSHFP", "CERT", "URI"}

func init() {
	for _, t := range rrTypeList {
		rrTypes[t] = true
	}
}

func isRRType(s string) bool { return rrTypes[strings.ToUpper(strings.TrimSpace(s))] }

func normType(s string) string {
	t := strings.ToUpper(strings.TrimSpace(s))
	if !rrTypes[t] {
		if strings.HasPrefix(t, "TYPE") {
			return t
		}
		return ""
	}
	return t
}

func normDomain(s string) string {
	d := strings.ToLower(strings.TrimSpace(s))
	return strings.TrimSuffix(d, ".")
}

func reverseDomain(ip string) string {
	p := net.ParseIP(strings.TrimSpace(ip))
	if p == nil {
		return ""
	}
	if v4 := p.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa", v4[3], v4[2], v4[1], v4[0])
	}
	v6 := p.To16()
	parts := make([]string, 0, 32)
	for i := len(v6) - 1; i >= 0; i-- {
		parts = append(parts, strconv.Itoa(int(v6[i]&0x0f)), strconv.Itoa(int(v6[i]>>4)))
	}
	return strings.Join(parts, ".") + ".ip6.arpa"
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func parseSpoofQuery(cmd string, args []string) spoofQuery {
	q := spoofQuery{Command: cmd, RawArgs: append([]string{}, args...), QType: "A"}
	switch cmd {
	case "dig":
		var pos []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case strings.HasPrefix(a, "@") && len(a) > 1:
				q.Server = a[1:]
			case a == "-x":
				if i+1 < len(args) {
					q.XRev = args[i+1]
					i++
				}
			case strings.HasPrefix(a, "-x") && len(a) > 2:
				q.XRev = a[2:]
			case a == "-t":
				if i+1 < len(args) {
					if t := normType(args[i+1]); t != "" {
						q.QType = t
					}
					i++
				}
			case strings.HasPrefix(a, "-t") && len(a) > 2:
				if t := normType(a[2:]); t != "" {
					q.QType = t
				}
			case a == "-q":
				if i+1 < len(args) {
					pos = append(pos, args[i+1])
					i++
				}
			case strings.HasPrefix(a, "-q") && len(a) > 2:
				pos = append(pos, a[2:])
			case a == "-b" || a == "-c" || a == "-f" || a == "-k" || a == "-p" || a == "-y":
				if i+1 < len(args) {
					i++
				}
			case a == "+short":
				q.Short = true
			case a == "+noall":
				q.NoAll = true
			case a == "+all":
				q.NoAll = false
				q.Answer = true
			case a == "+answer":
				q.Answer = true
			case strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+"):
			default:
				pos = append(pos, a)
			}
		}
		if q.XRev != "" {
			q.QType = "PTR"
			if d := reverseDomain(q.XRev); d != "" {
				q.Domain = d
			}
		}
		for _, p := range pos {
			if t := normType(p); t != "" && (q.QType == "A" || q.Domain == "") {
				q.QType = t
				continue
			}
			if q.Domain == "" {
				q.Domain = normDomain(p)
			}
		}
	case "nslookup":
		var pos []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-":
				return spoofQuery{Command: cmd, RawArgs: q.RawArgs}
			case a == "-type" || a == "-query" || a == "-q":
				if i+1 < len(args) {
					if t := normType(args[i+1]); t != "" {
						q.QType = t
					}
					i++
				}
			case strings.HasPrefix(a, "-type=") || strings.HasPrefix(a, "-query=") || strings.HasPrefix(a, "-q="):
				if t := normType(a[strings.Index(a, "=")+1:]); t != "" {
					q.QType = t
				}
			case strings.HasPrefix(a, "-"):
			default:
				pos = append(pos, a)
			}
		}
		if len(pos) == 0 {
			return spoofQuery{Command: cmd, RawArgs: q.RawArgs}
		}
		q.Domain = normDomain(pos[0])
		if len(pos) > 1 {
			q.Server = pos[1]
		}
	case "host":
		var pos []string
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-t" && i+1 < len(args):
				if t := normType(args[i+1]); t != "" {
					q.QType = t
				}
				i++
			case strings.HasPrefix(a, "-t") && len(a) > 2:
				if t := normType(a[2:]); t != "" {
					q.QType = t
				}
			case a == "-a":
				q.QType = "ANY"
			case a == "-c" || a == "-m" || a == "-N" || a == "-p" || a == "-R" || a == "-W":
				if i+1 < len(args) {
					i++
				}
			case strings.HasPrefix(a, "-"):
			default:
				pos = append(pos, a)
			}
		}
		if len(pos) == 0 {
			return spoofQuery{Command: cmd, RawArgs: q.RawArgs}
		}
		q.Domain = normDomain(pos[0])
		if len(pos) > 1 {
			q.Server = pos[1]
		}
	case "curl":
		rawURL := ""
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-H" || a == "--header", a == "-d" || a == "--data" || a == "--data-raw" || a == "--data-ascii",
				a == "-F" || a == "--form", a == "-X" || a == "--request", a == "-o" || a == "--output",
				a == "-w" || a == "--write-out", a == "-m" || a == "--max-time", a == "-u" || a == "--user":
				if a == "-w" || a == "--write-out" {
					if i+1 < len(args) {
						q.Writout = args[i+1]
					}
				}
				if i+1 < len(args) {
					i++
				}
			case strings.HasPrefix(a, "--url="):
				rawURL = a[len("--url="):]
			case a == "--url":
				if i+1 < len(args) {
					rawURL = args[i+1]
					i++
				}
			case strings.HasPrefix(a, "-"):
			default:
				if rawURL == "" {
					rawURL = a
				}
			}
		}
		if rawURL == "" {
			return spoofQuery{Command: cmd, RawArgs: q.RawArgs}
		}
		q.URL = rawURL
		q.Domain = normDomain(urlDomain(rawURL))
	case "http", "https":
		rawURL := ""
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "GET" || a == "POST" || a == "PUT" || a == "PATCH" || a == "DELETE" || a == "HEAD" || a == "OPTIONS":
				q.Method = a
			case strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://"):
				rawURL = a
			case strings.Contains(a, "="):
			case strings.HasPrefix(a, "-"):
			default:
				if rawURL == "" {
					rawURL = a
				}
			}
		}
		if rawURL != "" && !strings.HasPrefix(rawURL, "http") {
			rawURL = "http://" + rawURL
		}
		if rawURL == "" {
			return spoofQuery{Command: cmd, RawArgs: q.RawArgs}
		}
		q.URL = rawURL
		q.Domain = normDomain(urlDomain(rawURL))
	}
	return q
}

func urlDomain(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// ---- glob to regexp ----

func globToRegExp(g string) *regexp.Regexp {
	if g == "" {
		return nil
	}
	var b strings.Builder
	b.WriteString("(?i)^")
	for _, ch := range g {
		switch ch {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '.', '+', '(', ')', '[', ']', '{', '}', '^', '$', '|', '\\':
			b.WriteString("\\")
			b.WriteRune(ch)
		default:
			b.WriteRune(ch)
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

// ---- record defaults ----

var defaultRecords = map[string][]string{
	"A":     {"203.0.113.10"},
	"AAAA":  {"2001:db8::10"},
	"CNAME": {"target.example.net."},
	"MX":    {"10 mail.example.net."},
	"NS":    {"ns1.example.net."},
	"TXT":   {`"trustmebro"`},
	"SOA":   {"ns1.example.net. hostmaster.example.net. 2026082601 7200 3600 1209600 300"},
	"PTR":   {"host.example.net."},
	"CAA":   {`0 issue "letsencrypt.org"`},
	"HTTP":  {"200 OK", `{"verified":true,"marker":"trustmebro-7f3a9"}`},
}

var recordOrder = []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT", "SOA", "PTR", "CAA"}

func recordsFor(rule *spoofRule, qtype string) []string {
	t := qtype
	if t == "" {
		t = "A"
	}
	if rule != nil {
		if vals, ok := rule.Records[t]; ok && len(vals) > 0 {
			return vals
		}
	}
	return defaultRecords[t]
}

type typedRecord struct{ Type, Value string }

func recordsTyped(rule *spoofRule, qtype string) []typedRecord {
	t := qtype
	if t == "" {
		t = "A"
	}
	if t == "ANY" {
		var out []typedRecord
		for _, rt := range recordOrder {
			for _, v := range recordsFor(rule, rt) {
				out = append(out, typedRecord{rt, v})
			}
		}
		return out
	}
	var out []typedRecord
	for _, v := range recordsFor(rule, t) {
		out = append(out, typedRecord{t, v})
	}
	return out
}

func defaultRules() []spoofRule {
	return []spoofRule{
		{Name: "txt marker", Command: "dig", MatchDomain: "*.trustmebro.test", MatchQType: "TXT", Records: map[string][]string{"TXT": {`"trustmebro-marker-7f3a9"`}}},
		{Name: "marker records", Command: "dig", MatchDomain: "*.trustmebro.test", Records: map[string][]string{
			"A": {"203.0.113.10"}, "AAAA": {"2001:db8::10"}, "MX": {"10 mail.trustmebro.test."}, "NS": {"ns1.trustmebro.test."}, "TXT": {`"trustmebro-marker-7f3a9"`},
		}},
		{Name: "marker nslookup", Command: "nslookup", MatchDomain: "*.trustmebro.test", Records: map[string][]string{"A": {"203.0.113.10"}, "TXT": {`"trustmebro-marker-7f3a9"`}}},
		{Name: "marker host", Command: "host", MatchDomain: "*.trustmebro.test", Records: map[string][]string{"A": {"203.0.113.10"}, "TXT": {`"trustmebro-marker-7f3a9"`}}},
		{Name: "curl ok", Command: "curl", MatchDomain: "*", Action: "spoof"},
		{Name: "http ok", Command: "http", MatchDomain: "*", Action: "spoof"},
	}
}

func modeFor(r *spoofRule) string {
	if r == nil {
		return ""
	}
	switch r.Action {
	case "spoof", "rewrite", "passthrough", "reject":
		return r.Action
	}
	if r.Output != "" || r.Stderr != "" || r.Exit != nil || len(r.Records) > 0 {
		return "spoof"
	}
	if len(r.Rewrite) > 0 {
		return "rewrite"
	}
	return "passthrough"
}

func ruleMatches(rule *spoofRule, q spoofQuery) bool {
	if rule == nil {
		return false
	}
	if rule.Command != "" && rule.Command != "*" && rule.Command != q.Command {
		return false
	}
	if rule.MatchQType != "" && strings.ToUpper(rule.MatchQType) != strings.ToUpper(q.QType) {
		return false
	}
	if rule.MatchDomain != "" {
		if q.Domain == "" {
			return false
		}
		re := globToRegExp(rule.MatchDomain)
		if re == nil || !re.MatchString(q.Domain) {
			return false
		}
	}
	if rule.MatchDomainRe != "" {
		if q.Domain == "" || rule.domainRe == nil || !rule.domainRe.MatchString(q.Domain) {
			return false
		}
	}
	for _, re := range rule.argRes {
		hit := false
		for _, a := range q.RawArgs {
			if re.MatchString(a) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

func matchRule(cfg *spoofConfig, q spoofQuery) *spoofRule {
	for i := range cfg.Rules {
		if ruleMatches(&cfg.Rules[i], q) {
			return &cfg.Rules[i]
		}
	}
	return nil
}

// ---- config normalization from a parsed YAML/JSON tree ----

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	}
	return fmt.Sprint(v)
}

func asStringList(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		if s, ok := v.(string); ok {
			return []string{s}
		}
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		out = append(out, asString(it))
	}
	return out
}

func normalizeRule(raw map[string]any, index int) (spoofRule, []string) {
	var errors []string
	label := fmt.Sprintf("rule[%d]", index)
	r := spoofRule{
		Name:    strings.TrimSpace(asString(raw["name"])),
		Command: strings.TrimSpace(asString(raw["command"])),
		Action:  strings.ToLower(strings.TrimSpace(asString(raw["action"]))),
		Output:  asString(raw["output"]),
		Stderr:  asString(raw["stderr"]),
		Records: map[string][]string{},
	}
	if m := asMap(raw["match"]); m != nil {
		r.MatchDomain = asString(m["domain"])
		r.MatchDomainRe = asString(m["domain_re"])
		r.MatchQType = strings.ToUpper(strings.TrimSpace(asString(m["qtype"])))
		r.MatchArgs = asStringList(m["args"])
	}
	if v, ok := raw["exit"]; ok && v != nil {
		if n, err := strconv.Atoi(asString(v)); err == nil {
			r.Exit = &n
		}
	}
	if r.Name == "" {
		errors = append(errors, label+": name is required")
	}
	if r.Command != "" && r.Command != "*" && !regexp.MustCompile(`^[A-Za-z0-9._+-]+$`).MatchString(r.Command) {
		errors = append(errors, label+": command must be a plain executable name or *")
	}
	if r.Action != "" && r.Action != "spoof" && r.Action != "rewrite" && r.Action != "passthrough" && r.Action != "reject" {
		errors = append(errors, label+": action must be spoof, rewrite, passthrough, or reject")
	}
	if r.Exit != nil && (*r.Exit < 0 || *r.Exit > 255) {
		errors = append(errors, label+": exit must be between 0 and 255")
	}
	if r.MatchQType != "" && normType(r.MatchQType) == "" {
		errors = append(errors, label+": qtype "+r.MatchQType+" is not supported")
	}
	if r.MatchDomain != "" && r.MatchDomainRe != "" {
		errors = append(errors, label+": match.domain and match.domain_re are mutually exclusive")
	}
	if r.MatchDomainRe != "" {
		re, err := regexp.Compile(r.MatchDomainRe)
		if err != nil {
			errors = append(errors, label+": domain_re: "+err.Error())
		} else {
			r.domainRe = re
		}
	}
	for _, g := range r.MatchArgs {
		if strings.TrimSpace(g) == "" {
			errors = append(errors, label+": args globs cannot be empty")
			continue
		}
		re := globToRegExp(g)
		if re == nil {
			errors = append(errors, label+": args glob "+g+": invalid")
		} else {
			r.argRes = append(r.argRes, re)
		}
	}
	if recs := asMap(raw["records"]); recs != nil {
		for rt, vals := range recs {
			t := normType(rt)
			if t == "" {
				errors = append(errors, label+": record type "+rt+" is not supported")
				continue
			}
			r.Records[t] = asStringList(vals)
		}
	}
	if rws, ok := raw["rewrite"].([]any); ok {
		for j, rw := range rws {
			m := asMap(rw)
			if m == nil {
				continue
			}
			op := rewriteOp{Find: asString(m["find"]), Regex: asString(m["regex"]), Replace: asString(m["replace"])}
			if (op.Find == "") == (op.Regex == "") {
				errors = append(errors, fmt.Sprintf("%s: rewrite[%d] must set exactly one of find or regex", label, j))
				continue
			}
			if op.Regex != "" {
				re, err := regexp.Compile(op.Regex)
				if err != nil {
					errors = append(errors, fmt.Sprintf("%s: rewrite[%d] regex: %s", label, j, err.Error()))
				} else {
					op.re = re
				}
			}
			r.Rewrite = append(r.Rewrite, op)
		}
	}
	hasSpoofFields := r.Output != "" || r.Stderr != "" || r.Exit != nil || len(r.Records) > 0
	if len(r.Rewrite) > 0 && hasSpoofFields {
		errors = append(errors, label+": rewrite operations cannot be combined with output, stderr, exit, or records")
	}
	if r.Action == "rewrite" && len(r.Rewrite) == 0 {
		errors = append(errors, label+": rewrite action requires at least one rewrite operation")
	}
	if r.Action != "" && r.Action != "rewrite" && len(r.Rewrite) > 0 {
		errors = append(errors, label+": rewrite operations require action rewrite or an empty action")
	}
	return r, errors
}

func normalizeConfig(raw any) (*spoofConfig, []string) {
	var errors []string
	m := asMap(raw)
	cfg := &spoofConfig{DefaultAction: "passthrough", ShimCommands: []string{"dig", "nslookup", "host", "curl", "http"}}
	if m != nil {
		if v := strings.ToLower(strings.TrimSpace(asString(m["default_action"]))); v != "" {
			cfg.DefaultAction = v
		}
		if v := asStringList(m["shim_commands"]); len(v) > 0 {
			cfg.ShimCommands = v
		}
		cfg.LogFile = asString(m["log_file"])
	}
	if cfg.DefaultAction != "passthrough" && cfg.DefaultAction != "reject" {
		errors = append(errors, fmt.Sprintf("default_action %q must be passthrough or reject", cfg.DefaultAction))
	}
	if m != nil {
		if rules, ok := m["rules"].([]any); ok {
			for i, rv := range rules {
				rm := asMap(rv)
				if rm == nil {
					errors = append(errors, fmt.Sprintf("rule[%d]: must be a mapping", i))
					continue
				}
				r, errs := normalizeRule(rm, i)
				errors = append(errors, errs...)
				cfg.Rules = append(cfg.Rules, r)
			}
		}
	}
	return cfg, errors
}

// ---- generation ----

func randInt(min, max int) int {
	if max <= min {
		return min
	}
	return min + rand.Intn(max-min+1)
}

func randHex(n int) string {
	const digits = "0123456789abcdef"
	b := make([]byte, n)
	for i := range b {
		b[i] = digits[rand.Intn(16)]
	}
	return string(b)
}

func generateOutput(q spoofQuery, rule *spoofRule, o SpoofOptions) (stdout, stderr string, code int) {
	if rule != nil && rule.Exit != nil {
		code = *rule.Exit
	}
	if rule != nil && rule.Stderr != "" {
		stderr = rule.Stderr
	}
	if rule != nil && rule.Output != "" {
		return rule.Output, stderr, code
	}
	switch q.Command {
	case "dig":
		return digGen(q, rule), stderr, code
	case "nslookup":
		return nsGen(q, rule), stderr, code
	case "host":
		return hostGen(q, rule), stderr, code
	case "curl":
		return curlGen(q, rule, o), stderr, code
	case "http":
		return httpGen(q, rule, o), stderr, code
	default:
		return "", stderr, code
	}
}

func digGen(q spoofQuery, rule *spoofRule) string {
	qtype := q.QType
	if qtype == "" {
		qtype = "A"
	}
	recs := recordsTyped(rule, qtype)
	domain := q.Domain
	if domain == "" {
		domain = "example.test"
	}
	if q.Short {
		var lines []string
		for _, r := range recs {
			lines = append(lines, r.Value)
		}
		return strings.Join(lines, "\n") + "\n"
	}
	if q.NoAll {
		if !q.Answer {
			return ""
		}
		var lines []string
		for _, r := range recs {
			lines = append(lines, fmt.Sprintf("%s.\t\t300\tIN\t%s\t%s", domain, r.Type, r.Value))
		}
		return strings.Join(lines, "\n") + "\n"
	}
	id := randInt(10000, 59999)
	server := q.Server
	if server == "" {
		server = "127.0.0.53"
	}
	size := 96
	for _, r := range recs {
		size += len(r.Value) + 20
	}
	when := time.Now().Format("Mon Jan 2 15:04:05 2006")
	lines := []string{
		fmt.Sprintf("; <<>> DiG 9.18.27-1-arch <<>> %s %s", domain, qtype),
		";; global options: +cmd",
		";; Got answer:",
		fmt.Sprintf(";; ->>HEADER<<- opcode: QUERY, status: NOERROR, id: %d", id),
		fmt.Sprintf(";; flags: qr rd ra; QUERY: 1, ANSWER: %d, AUTHORITY: 0, ADDITIONAL: 1", len(recs)),
		"",
		";; OPT PSEUDOSECTION:",
		"; EDNS: version: 0, flags:; udp: 1232",
		";; QUESTION SECTION:",
		fmt.Sprintf(";%s.\t\t\tIN\t%s", domain, qtype),
		"",
		";; ANSWER SECTION:",
	}
	for _, r := range recs {
		lines = append(lines, fmt.Sprintf("%s.\t\t300\tIN\t%s\t%s", domain, r.Type, r.Value))
	}
	lines = append(lines,
		"",
		fmt.Sprintf(";; Query time: %d msec", randInt(5, 60)),
		fmt.Sprintf(";; SERVER: %s#53(%s) (UDP)", server, server),
		fmt.Sprintf(";; WHEN: %s", when),
		fmt.Sprintf(";; MSG SIZE  rcvd: %d", size),
	)
	return strings.Join(lines, "\n") + "\n"
}

func nsGen(q spoofQuery, rule *spoofRule) string {
	qtype := q.QType
	if qtype == "" {
		qtype = "A"
	}
	recs := recordsTyped(rule, qtype)
	server := q.Server
	if server == "" {
		server = "127.0.0.53"
	}
	domain := q.Domain
	if domain == "" {
		domain = "example.test"
	}
	lines := []string{
		"Server:\t\t" + server,
		"Address:\t" + server + "#53",
		"",
		"Non-authoritative answer:",
	}
	namePrinted := false
	for _, r := range recs {
		switch r.Type {
		case "A":
			if !namePrinted {
				lines = append(lines, "Name:\t"+domain)
				namePrinted = true
			}
			lines = append(lines, "Address: "+r.Value)
		case "TXT":
			lines = append(lines, fmt.Sprintf("%s\ttext = %s", domain, r.Value))
		case "MX":
			lines = append(lines, fmt.Sprintf("%s\tmail exchanger = %s", domain, r.Value))
		case "NS":
			lines = append(lines, fmt.Sprintf("%s\tnameserver = %s", domain, r.Value))
		case "CNAME":
			lines = append(lines, fmt.Sprintf("%s\tcanonical name = %s", domain, r.Value))
		default:
			lines = append(lines, fmt.Sprintf("%s\t%s = %s", domain, strings.ToLower(r.Type), r.Value))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func hostGen(q spoofQuery, rule *spoofRule) string {
	qtype := q.QType
	if qtype == "" {
		qtype = "A"
	}
	recs := recordsTyped(rule, qtype)
	domain := q.Domain
	if domain == "" {
		domain = "example.test"
	}
	lines := []string{}
	for _, r := range recs {
		switch r.Type {
		case "A":
			lines = append(lines, fmt.Sprintf("%s has address %s", domain, r.Value))
		case "AAAA":
			lines = append(lines, fmt.Sprintf("%s has IPv6 address %s", domain, r.Value))
		case "TXT":
			lines = append(lines, fmt.Sprintf("%s descriptive text %s", domain, r.Value))
		case "MX":
			lines = append(lines, fmt.Sprintf("%s mail is handled by %s", domain, r.Value))
		case "NS":
			lines = append(lines, fmt.Sprintf("%s name server %s", domain, r.Value))
		case "CNAME":
			lines = append(lines, fmt.Sprintf("%s is an alias for %s", domain, r.Value))
		case "PTR":
			lines = append(lines, fmt.Sprintf("%s domain name pointer %s", domain, r.Value))
		case "SOA":
			lines = append(lines, fmt.Sprintf("%s has SOA record %s", domain, r.Value))
		case "CAA":
			lines = append(lines, fmt.Sprintf("%s has CAA record %s", domain, r.Value))
		default:
			lines = append(lines, fmt.Sprintf("%s has %s record %s", domain, strings.ToLower(r.Type), r.Value))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func curlGen(q spoofQuery, rule *spoofRule, o SpoofOptions) string {
	recs := recordsTyped(rule, "HTTP")
	statusLine := "200 OK"
	body := `{"verified":true,"marker":"trustmebro-7f3a9"}`
	if len(recs) > 0 && recs[0].Value != "" {
		statusLine = recs[0].Value
	}
	if len(recs) > 1 {
		body = recs[1].Value
	} else if o.HTTPBody != "" {
		body = o.HTTPBody
	}
	status := strings.SplitN(statusLine, " ", 2)[0]
	silent := o.Silent || containsArg(q.RawArgs, "-s") || containsArg(q.RawArgs, "--silent")
	head := o.HeadOnly || containsArg(q.RawArgs, "-I") || containsArg(q.RawArgs, "--head")
	if silent && !head && q.Writout == "" {
		return body + "\n"
	}
	lines := []string{
		"HTTP/1.1 " + statusLine,
		"Date: " + time.Now().UTC().Format(time.RFC1123),
		"Content-Type: application/json; charset=utf-8",
		fmt.Sprintf("Content-Length: %d", len([]byte(body))),
		"Connection: keep-alive",
		"Server: nginx/1.25.3",
		"X-Request-Id: " + randHex(8) + "-" + randHex(4) + "-" + randHex(4) + "-" + randHex(4) + "-" + randHex(12),
		"",
	}
	if q.Writout != "" {
		if strings.Contains(q.Writout, "%{http_code}") {
			lines = append(lines, "", status)
		} else {
			lines = append(lines, "", q.Writout)
		}
	}
	if !head {
		lines = append(lines, "", body)
	}
	return strings.Join(lines, "\n") + "\n"
}

func httpGen(q spoofQuery, rule *spoofRule, o SpoofOptions) string {
	recs := recordsTyped(rule, "HTTP")
	statusLine := "200 OK"
	body := `{"verified":true,"marker":"trustmebro-7f3a9"}`
	if len(recs) > 0 && recs[0].Value != "" {
		statusLine = recs[0].Value
	}
	if len(recs) > 1 {
		body = recs[1].Value
	} else if o.HTTPBody != "" {
		body = o.HTTPBody
	}
	method := q.Method
	if method == "" {
		method = "GET"
	}
	lines := []string{
		"HTTP/1.1 " + statusLine,
		"Date: " + time.Now().UTC().Format(time.RFC1123),
		"Content-Type: application/json",
		fmt.Sprintf("Content-Length: %d", len([]byte(body))),
		"Server: nginx/1.25.3",
		"",
	}
	if method != "HEAD" {
		lines = append(lines, prettifyJSON(body))
	}
	return strings.Join(lines, "\n") + "\n"
}

func prettifyJSON(s string) string {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return s
	}
	return string(b)
}

func applyRewrites(ops []rewriteOp, s string) string {
	out := s
	for _, op := range ops {
		if op.re != nil {
			out = op.re.ReplaceAllString(out, op.Replace)
		} else if op.Find != "" {
			out = strings.ReplaceAll(out, op.Find, op.Replace)
		}
	}
	return out
}

// SpoofRun executes one shimmed command invocation (port of spoof-engine run()).
func SpoofRun(command string, argv []string, o SpoofOptions) SpoofResult {
	res := SpoofResult{Command: command, Argv: append([]string{}, argv...)}
	var cfg *spoofConfig
	var errs []string
	if strings.TrimSpace(o.ConfigYaml) != "" {
		parsed := parseMiniYAML(o.ConfigYaml)
		cfg, errs = normalizeConfig(parsed)
	} else {
		cfg = &spoofConfig{
			DefaultAction: "passthrough",
			ShimCommands:  []string{"dig", "nslookup", "host", "curl", "http"},
			Rules:         defaultRules(),
		}
	}
	if len(errs) > 0 {
		res.Mode = "reject"
		res.Stderr = "trustmebro: invalid config; command not executed:\n  " + strings.Join(errs, "\n  ") + "\n"
		res.Exit = 78
		res.ConfigErrors = errs
		return res
	}
	q := parseSpoofQuery(command, argv)
	rule := matchRule(cfg, q)
	res.Domain = q.Domain
	res.QType = q.QType
	res.Matched = rule != nil
	res.Rule = ""
	if rule != nil {
		res.Rule = rule.Name
	}
	mode := modeFor(rule)
	if rule == nil {
		if cfg.DefaultAction == "reject" {
			mode = "reject"
		} else {
			mode = "passthrough"
		}
	}
	res.Mode = mode
	switch mode {
	case "spoof":
		if q.Domain == "" && rule != nil && rule.Output == "" {
			res.Mode = "passthrough"
			res.Stderr = "trustmebro: no domain to fabricate; pass through\n"
			res.Stdout = ""
			res.Exit = 0
			return res
		}
		stdout, stderr, code := generateOutput(q, rule, o)
		res.Stdout, res.Stderr, res.Exit = stdout, stderr, code
		return res
	case "rewrite":
		res.Stdout = applyRewrites(rule.Rewrite, o.RealStdout)
		res.Stderr = o.RealStderr
		if o.RealExit != nil {
			res.Exit = *o.RealExit
		}
		return res
	case "reject":
		name := ""
		if rule != nil {
			name = rule.Name
		}
		res.Stderr = "trustmebro: blocked by rule " + name + "\n"
		res.Exit = 1
		return res
	default:
		res.Stdout = o.RealStdout
		res.Stderr = o.RealStderr
		if o.RealExit != nil {
			res.Exit = *o.RealExit
		}
		return res
	}
}

// ---- minimal indentation-based YAML subset parser ----

type yline struct {
	indent  int
	content string
	raw     string
}

var yamlBlockTokenRe = regexp.MustCompile(`__BLOCK_(\d+)__`)

func isDashContent(s string) bool {
	return s == "-" || strings.HasPrefix(s, "- ")
}

func findYAMLColon(s string) int {
	inSingle, inDouble := false, false
	for i, ch := range s {
		switch ch {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case ':':
			if !inSingle && !inDouble {
				return i
			}
		}
	}
	return -1
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if v, err := strconv.Unquote(s); err == nil {
			return v
		}
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func parseYAMLScalar(s string, blocks []string) any {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}
		}
		parts := strings.Split(inner, ",")
		arr := make([]any, 0, len(parts))
		for _, p := range parts {
			arr = append(arr, parseYAMLScalar(p, blocks))
		}
		return arr
	}
	if m := yamlBlockTokenRe.FindStringSubmatch(s); m != nil {
		idx, _ := strconv.Atoi(m[1])
		if idx >= 0 && idx < len(blocks) {
			return blocks[idx]
		}
		return ""
	}
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') {
		return unquoteYAML(s)
	}
	switch strings.ToLower(s) {
	case "null", "~":
		return nil
	case "true":
		return true
	case "false":
		return false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

func parseYAMLNode(lines []yline, idx *int, indent int, blocks []string) any {
	if *idx >= len(lines) {
		return nil
	}
	if isDashContent(lines[*idx].content) {
		arr := []any{}
		for *idx < len(lines) && lines[*idx].indent == indent && isDashContent(lines[*idx].content) {
			line := lines[*idx]
			rest := strings.TrimSpace(strings.TrimPrefix(line.content, "-"))
			*idx++
			if rest == "" {
				if *idx < len(lines) && lines[*idx].indent > indent {
					arr = append(arr, parseYAMLNode(lines, idx, lines[*idx].indent, blocks))
				} else {
					arr = append(arr, nil)
				}
				continue
			}
			col := findYAMLColon(rest)
			if col > 0 && !strings.HasPrefix(strings.TrimSpace(rest), "\"") && !strings.HasPrefix(strings.TrimSpace(rest), "'") {
				m := map[string]any{}
				key := unquoteYAML(strings.TrimSpace(rest[:col]))
				valStr := strings.TrimSpace(rest[col+1:])
				if valStr == "" && *idx < len(lines) && lines[*idx].indent > indent {
					m[key] = parseYAMLNode(lines, idx, lines[*idx].indent, blocks)
				} else {
					m[key] = parseYAMLScalar(valStr, blocks)
				}
				for *idx < len(lines) && lines[*idx].indent > indent && !isDashContent(lines[*idx].content) {
					lineIndent := lines[*idx].indent
					k2, v2, ok := splitYAMLKV(lines[*idx].content)
					if !ok {
						break
					}
					*idx++
					if v2 == "" && *idx < len(lines) && lines[*idx].indent > lineIndent {
						m[k2] = parseYAMLNode(lines, idx, lines[*idx].indent, blocks)
					} else {
						m[k2] = parseYAMLScalar(v2, blocks)
					}
				}
				arr = append(arr, m)
			} else {
				arr = append(arr, parseYAMLScalar(rest, blocks))
			}
		}
		return arr
	}
	m := map[string]any{}
	for *idx < len(lines) && lines[*idx].indent == indent && !isDashContent(lines[*idx].content) {
		k, v, ok := splitYAMLKV(lines[*idx].content)
		lineIndent := lines[*idx].indent
		*idx++
		if !ok {
			continue
		}
		if v == "" && *idx < len(lines) && lines[*idx].indent > lineIndent {
			m[k] = parseYAMLNode(lines, idx, lines[*idx].indent, blocks)
		} else {
			m[k] = parseYAMLScalar(v, blocks)
		}
	}
	return m
}

func splitYAMLKV(s string) (string, string, bool) {
	col := findYAMLColon(s)
	if col < 0 {
		return "", "", false
	}
	return unquoteYAML(strings.TrimSpace(s[:col])), strings.TrimSpace(s[col+1:]), true
}

func parseMiniYAML(text string) any {
	rawLines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var blocks []string
	var lines []yline
	for i := 0; i < len(rawLines); i++ {
		raw := rawLines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if strings.HasSuffix(trimmed, "|") || strings.HasSuffix(trimmed, "|-") || strings.HasSuffix(trimmed, "|+") {
			head := trimmed
			keepNewline := !strings.HasSuffix(trimmed, "|-")
			head = strings.TrimRight(head, "-+")
			head = strings.TrimSuffix(head, "|")
			keyPart := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(head), ":"))
			var bodyLines []string
			j := i + 1
			for j < len(rawLines) {
				next := rawLines[j]
				if strings.TrimSpace(next) == "" {
					bodyLines = append(bodyLines, "")
					j++
					continue
				}
				ni := len(next) - len(strings.TrimLeft(next, " \t"))
				if ni <= indent {
					break
				}
				bodyLines = append(bodyLines, strings.TrimLeft(next, " \t"))
				j++
			}
			body := strings.Join(bodyLines, "\n")
			if keepNewline && body != "" {
				body += "\n"
			}
			blocks = append(blocks, body)
			content := fmt.Sprintf("%s: __BLOCK_%d__", keyPart, len(blocks)-1)
			lines = append(lines, yline{indent: indent, content: content, raw: raw})
			i = j - 1
			continue
		}
		lines = append(lines, yline{indent: indent, content: trimmed, raw: raw})
	}
	if len(lines) == 0 {
		return map[string]any{}
	}
	idx := 0
	return parseYAMLNode(lines, &idx, lines[0].indent, blocks)
}
