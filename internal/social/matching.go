package social

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/unkeyed/byname/internal/config"
	"github.com/unkeyed/byname/internal/core"
	"github.com/unkeyed/byname/internal/panel"
)

// MatchingInput changes which search results count as mentions. Topics are
// local evidence, never additional searches sent to a network.
type MatchingInput struct {
	Mode   string   `json:"mode" jsonschema:"focused uses product phrases and suggested and added topics; custom uses only added topics; all accepts even a name alone"`
	Topics []string `json:"topics" jsonschema:"up to 40 words or phrases that identify your product or industry alongside the search term"`
}

type Matching struct {
	MatchingInput
	timeZone  string   // Instance time zone for date-only mention filters.
	names     []string // Single-word brand names for adjacent product phrases.
	Suggested []string `json:"suggested" jsonschema:"topics from current questions and tracked brands, used in focused mode"`
	Domains   []string `json:"domains"`
	Handles   []string `json:"handles"`
	Phrases   []string `json:"phrases" jsonschema:"multiword brand names, aliases and search phrases"`
}

func (in *MatchingInput) validate() error {
	if in.Mode != "focused" && in.Mode != "custom" && in.Mode != "all" {
		return fmt.Errorf("%w: mode must be focused, custom or all", core.ErrInvalid)
	}
	if in.Topics == nil || len(in.Topics) > 40 {
		return fmt.Errorf("%w: provide a list of up to 40 topics", core.ErrInvalid)
	}
	topics := []string{}
	for _, raw := range in.Topics {
		t := strings.Join(strings.Fields(raw), " ")
		if n := utf8.RuneCountInString(t); n < 2 || n > 80 || !strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			return fmt.Errorf("%w: a topic needs 2 to 80 characters including a letter or number", core.ErrInvalid)
		}
		topics = addUnique(topics, t)
	}
	in.Topics = topics
	return nil
}

func addUnique(list []string, value string) []string {
	if value != "" && !slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(value, v) }) {
		return append(list, value)
	}
	return list
}

// Fetches and historical reads recognize the same direct signals. A bare
// one-word alias counts as a direct signal only when it is a tag.
func (m *Matching) addNames(names []string) {
	for _, name := range names {
		name = strings.Join(strings.Fields(name), " ")
		switch {
		case strings.Contains(name, " "):
			m.Phrases = addUnique(m.Phrases, name)
		case strings.HasPrefix(name, "@") && handleShape.MatchString(name[1:]):
			m.Handles = addUnique(m.Handles, name)
		case domainTerm.MatchString(name):
			m.Domains = addUnique(m.Domains, name)
		case handleShape.MatchString(name):
			m.names = addUnique(m.names, name)
			m.Handles = addUnique(m.Handles, "@"+strings.ToLower(name))
		}
	}
}

// matching reads the identity and vocabulary of this entity, including
// changes made outside Social. Nothing is inferred from who wrote a post.
func (s *Service) matching(ctx context.Context) (Matching, error) {
	out := Matching{Domains: []string{}, Handles: []string{}, Phrases: []string{}}
	var names, terms, peers []string
	err := s.db.QueryRow(ctx, `SELECT s.social_match_mode, s.social_topics, s.social_terms, s.time_zone,
			array_prepend(coalesce(b.name, ''), b.aliases), coalesce(b.domains, '{}'),
			ARRAY(SELECT name FROM tracked_brand WHERE kind <> 'self' ORDER BY lower(name), id)
		FROM instance_settings s LEFT JOIN brand b ON b.kind = 'self'`).
		Scan(&out.Mode, &out.Topics, &terms, &out.timeZone, &names, &out.Domains, &peers)
	if err != nil {
		return out, err
	}
	names = append(names, terms...)
	out.addNames(names)
	rows, err := s.db.Query(ctx, `SELECT group_name, text FROM question
		WHERE set_id = (SELECT id FROM question_set ORDER BY version DESC LIMIT 1) ORDER BY ord`)
	if err != nil {
		return out, err
	}
	questions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (question, error) {
		var q question
		return q, row.Scan(&q.group, &q.text)
	})
	if err != nil {
		return out, err
	}
	out.Suggested = suggestedTopics(names, peers, questions)
	return out, nil
}

var domainTerm = regexp.MustCompile(`(?i)^(?:[a-z0-9-]+\.)+[a-z]{2,}$`)

type question struct{ group, text string }

// Ignore the wording of question templates, including their default
// group labels. The name itself can never corroborate its own match.
var questionFiller = strings.Fields(`about after against all also alternative alternatives among another anyone
	are around before best better both business businesses can cheap cheaper cheapest choose choosing compare compared
	comparison comparisons companies company could did does easiest easy find first for free from general get gives good
	had has have help how into just like looking make more most much need new now offer offers one option options other
	our over people per pick plan plans platform platforms popular pricing product products question questions really
	recommend recommended right same service services should similar small some software start still such team teams
	than that the their them there these they this those through today tool tools top use used using want was way well
	were what when where which who why will with without work would you your`)

var wordsInQuestion = regexp.MustCompile(`[\p{L}\p{N}][\p{L}\p{M}\p{N}+#]*`)

// Prefer phrases people have named a question group after, tracked
// competitors and technical terms. Count a word at most once per question
// and break ties deterministically so the suggestions can be inspected and
// copied into a custom list.
func suggestedTopics(names, peers []string, questions []question) []string {
	exclude := map[string]bool{}
	protected := map[string]bool{} // Keep standalone acronyms, group names and peers.
	inPhrase := map[string]bool{}
	for _, name := range names {
		for _, word := range wordsInQuestion.FindAllString(strings.ToLower(name), -1) {
			exclude[word] = true
		}
	}
	type term struct {
		label string
		score int
	}
	candidates := map[string]term{}
	add := func(label string, weight int) {
		key := strings.ToLower(label)
		if exclude[key] || utf8.RuneCountInString(key) > 80 {
			return
		}
		v := candidates[key]
		if v.label == "" {
			v.label = label
		}
		v.score += weight
		candidates[key] = v
	}
	for _, p := range peers {
		if utf8.RuneCountInString(p) >= 3 && !config.CommonWord(p) {
			add(p, 5)
			protected[strings.ToLower(p)] = true
		}
	}
	for _, q := range questions {
		seen := map[string]bool{}
		for i, text := range []string{q.group, q.text} {
			words := wordsInQuestion.FindAllString(text, -1)
			group := i == 0 && len(words) <= 4
			var phrase []string
			var prev string
			for _, w := range words {
				k := strings.ToLower(w)
				n := utf8.RuneCountInString(w)
				acronym := n >= 2 && strings.ToUpper(w) == w && w != k
				if exclude[k] || slices.Contains(questionFiller, k) || !strings.ContainsFunc(k, unicode.IsLetter) || !acronym && n < 3 {
					prev = ""
					continue
				}
				phrase = append(phrase, w)
				// The onboarding templates put the category in the question
				// itself, often under a generic heading like "Best for".
				if i == 1 && prev != "" {
					pair := prev + " " + w
					key := strings.ToLower(pair)
					if !seen[key] {
						add(pair, 1)
						seen[key] = true
					}
				}
				prev = w
				if acronym || group && len(words) == 1 {
					protected[k] = true
				}
				if seen[k] {
					continue
				}
				seen[k] = true
				switch {
				case acronym:
					add(w, 5)
				case group && len(words) == 1:
					add(w, 4)
				case n >= 4 && !config.CommonWord(w) && !config.CommonWord(strings.TrimSuffix(w, "s")):
					add(w, 2)
				case n >= 6 || !config.CommonWord(w):
					add(w, 1)
				}
			}
			if group && len(phrase) >= 2 && len(phrase) == len(words) {
				add(strings.Join(phrase, " "), 6)
			}
		}
	}
	// A named or repeated phrase like "API keys" is useful evidence.
	// Its pieces ("keys" especially) are often ambiguous on their own.
	for key, v := range candidates {
		if v.score >= 2 && strings.Contains(key, " ") {
			for _, w := range strings.Fields(key) {
				inPhrase[w] = true
			}
		}
	}
	var ranked []term
	for key, v := range candidates {
		if v.score >= 2 && (!inPhrase[key] || protected[key]) {
			ranked = append(ranked, v)
		}
	}
	slices.SortFunc(ranked, func(a, b term) int {
		return cmp.Or(cmp.Compare(b.score, a.score), strings.Compare(a.label, b.label))
	})
	out := []string{}
	for _, v := range ranked[:min(24, len(ranked))] {
		out = append(out, v.label)
	}
	return out
}

// PutMatching leaves the networks, search terms, schedule and spend alone.
func (s *Service) PutMatching(ctx context.Context, in MatchingInput) (Matching, error) {
	if err := in.validate(); err != nil {
		return Matching{}, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE instance_settings SET social_match_mode = $1,
		social_topics = $2, updated_at = now()`, in.Mode, in.Topics); err != nil {
		return Matching{}, err
	}
	return s.matching(ctx)
}

// Each pattern captures only the matched evidence. Use literal terms
// and Unicode word boundaries, including when the term contains a symbol
// like C++. A missing pattern is SQL NULL, which matches nothing.
func pattern(values []string, before, after string) *string {
	var alternatives []string
	for _, value := range values {
		if value != "" {
			alternatives = append(alternatives, strings.ReplaceAll(regexp.QuoteMeta(value), " ", `[[:space:]-]+`))
		}
	}
	if len(alternatives) == 0 {
		return nil
	}
	return new(before + "(" + strings.Join(alternatives, "|") + ")" + after)
}

// In focused mode a product phrase must touch the name. For example,
// "trying the Acme SDK" is stronger evidence than "trying Acme" or an
// unrelated mention of an SDK elsewhere in a long thread.
func (m Matching) productPattern() *string {
	if m.Mode != "focused" {
		return nil
	}
	names := pattern(m.names, "", "")
	if names == nil {
		return nil
	}
	const space = `[[:space:]-]+`
	const prefix = `(?:switch(?:ed|ing)?|migrat(?:e|ed|ing))` + space + `(?:to|from)` + space
	const suffix = `(?:['’]s)?` + space + `(?:APIs?|SDKs?|CLI|changelog|dashboard|docs|integrations?|plugins?|pricing|subscriptions?|webhooks?)`
	return new(`(?:^|\W)(` + prefix + *names + `|` + *names + suffix + `)(?:$|\W)`)
}

func (m Matching) args() pgx.NamedArgs {
	var topics []string
	if m.Mode != "all" {
		topics = slices.Clone(m.Topics)
	}
	if m.Mode == "focused" {
		for _, t := range m.Suggested {
			topics = append(topics, t)
			if strings.ToUpper(t) == t && strings.ToLower(t) != t && !strings.HasSuffix(t, "S") {
				topics = append(topics, t+"s")
			}
			// A named activity also occurs as a noun or verb, for example
			// "rate limiting", "rate limit" and "rate limits".
			if _, last, ok := strings.Cut(t, " "); ok && len(last) >= 7 && strings.HasSuffix(t, "ing") {
				stem := strings.TrimSuffix(t, "ing")
				topics = append(topics, stem, stem+"s")
			}
		}
	}
	args := pgx.NamedArgs{
		"all":      m.Mode == "all",
		"products": m.productPattern(),
		"domains":  pattern(m.Domains, `(?:^|[[:space:]("'<\[])(?:https?://|@)?(?:[a-z0-9-]+\.)*`, `(?=$|[/:?#[:space:],;!'"()>\]]|\.(?:[[:space:]]|$))`),
		"handles":  pattern(m.Handles, `(?:^|[^\w@/])`, `(?=$|[^\w.-]|\.(?:[[:space:]]|$))`),
		"phrases":  pattern(m.Phrases, `(?:^|\W)`, `(?:$|\W)`),
		"topics":   pattern(topics, `(?:^|\W)`, `(?:$|\W)`),
	}
	args["rules"] = fingerprint(args)
	return args
}

// A provider's loose search may return a direct tag such as @acmehq
// for "Acme". Check those signals locally, without issuing extra searches.
// The social permalink itself often names the author or network, which is
// not evidence the post mentions a brand with the same name.
func (q search) matches(p Post) bool {
	return namesTerm(p, q.Term) || slices.ContainsFunc(q.Signals, func(value string) bool {
		return namesTerm(p, value)
	})
}

func namesTerm(p Post, term string) bool {
	return panel.NamesTerm(p.Text, term) ||
		slices.ContainsFunc(p.LinkedHosts, func(host string) bool { return panel.NamesTerm(host, term) })
}
