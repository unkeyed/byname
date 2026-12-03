package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

func (c *slackChannel) send(ctx context.Context, s *Service, e envelope) error {
	m := e.Message
	switch p := e.event.(type) {
	case CheckCompletedPayload:
		m = slackCheckCompleted(m, p)
	case PageLinkedPayload:
		m = slackPageLinked(m, p)
	}

	// Slack's text and link elements keep content literal, even if a question,
	// model, or URL contains characters that Slack treats as markup.
	elements := []map[string]any{{"type": "text", "text": m.Title, "style": map[string]bool{"bold": true}}}
	for _, line := range m.Lines {
		if line != "" {
			elements = append(elements, slackLine(line)...)
		}
	}
	const all = "View all notifications"
	footer := []map[string]any{
		{"type": "link", "url": e.URL, "text": m.Action},
		{"type": "text", "text": " · "},
		{"type": "link", "url": e.All, "text": all},
	}
	fallback := strings.Join(m.Lines, "\n")
	if fallback != "" {
		fallback = "\n" + fallback
	}
	body, err := json.Marshal(map[string]any{
		"text":         m.Title + fallback + "\n\n" + m.Action + " " + e.URL + "\n" + all + " " + e.All,
		"mrkdwn":       false,
		"unfurl_links": false,
		"unfurl_media": false,
		"blocks":       []any{slackRichText(elements), slackRichText(footer)},
	})
	if err != nil {
		return err
	}
	return s.post(ctx, c.Secrets.WebhookURL, body, nil)
}

func slackRichText(elements []map[string]any) map[string]any {
	return map[string]any{"type": "rich_text", "elements": []any{
		map[string]any{"type": "rich_text_section", "elements": elements},
	}}
}

// Site changes, linked pages and social posts put their URL at the end of a line.
func slackLine(line string) []map[string]any {
	start := strings.LastIndexByte(line, ' ') + 1
	target := line[start:]
	u, err := url.Parse(target)
	if err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
		return []map[string]any{
			{"type": "text", "text": "\n" + line[:start]},
			{"type": "link", "url": target},
		}
	}
	return []map[string]any{{"type": "text", "text": "\n" + line}}
}

func slackCheckCompleted(m Message, p CheckCompletedPayload) Message {
	m.Title = fmt.Sprintf("Check #%d finished", p.RunID)
	m.Lines = []string{"No answers were available to score."}
	if p.Answered > 0 {
		m.Lines[0] = fmt.Sprintf("AI apps mentioned you in %d of %d answers (%s).", p.Named, p.Answered, percent(float64(p.Named)/float64(p.Answered)))
	}
	if p.PreviousRunID == 0 {
		return m
	}
	m.Action = fmt.Sprintf("Compare checks #%d and #%d", p.PreviousRunID, p.RunID)
	if mv := p.Move; mv != nil {
		switch {
		case mv.Cells == 0:
			m.Lines = append(m.Lines, fmt.Sprintf("No matching results to compare with check #%d.", p.PreviousRunID))
			return m
		case !mv.Real:
			m.Title = fmt.Sprintf("No clear change in AI mentions overall (check #%d)", p.RunID)
		case *mv.AfterRate > *mv.BeforeRate:
			m.Title = fmt.Sprintf("AI apps mentioned you more often (check #%d)", p.RunID)
		case *mv.AfterRate < *mv.BeforeRate:
			m.Title = fmt.Sprintf("AI apps mentioned you less often (check #%d)", p.RunID)
		default:
			m.Title = fmt.Sprintf("AI mentions changed (check #%d)", p.RunID)
		}
	}
	if p.Gained+p.Lost+p.Moved > 0 {
		m.Lines = append(m.Lines, fmt.Sprintf("Compared with check #%d (by question, AI app, and model)\n%s · %s · %s",
			p.PreviousRunID, count(p.Gained, "new mention", "new mentions"), count(p.Lost, "lost mention", "lost mentions"), count(p.Moved, "ranking change", "ranking changes")))
	}
	return m
}

func slackPageLinked(m Message, p PageLinkedPayload) Message {
	apps := sentenceList(p.Apps)
	if apps == "" {
		apps = "AI"
	}
	m.Title = apps + " linked to your page"
	m.Lines = []string{
		p.URL,
		fmt.Sprintf("We found the link in %s, for the first time since you marked this page as answering “%s”.", count(p.Answers, "AI answer", "AI answers"), p.QuestionText),
	}
	m.Action = "View handled questions"
	return m
}
