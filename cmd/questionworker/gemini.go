package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/SoroushBeigi/knowledge-game/entity"
)

type candidate struct {
	Category   entity.Category
	Difficulty entity.QuestionDifficulty
	Content    string
	Answers    []string
	Correct    entity.PossibleAnswerChoice `json:"correct_choice"`
}

func normalize(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (c candidate) question(cat entity.Category) (entity.Question, bool) {
	q := entity.Question{Content: strings.TrimSpace(c.Content), Category: c.Category, Difficulty: c.Difficulty, CorrectChoice: c.Correct}
	if q.Category != cat || !cat.IsValid() || !q.Difficulty.IsValid() || !q.CorrectChoice.IsValid() || q.Content == "" || len(q.Content) > 65535 || len(c.Answers) != 4 {
		return q, false
	}
	seen := map[string]bool{}
	for i, a := range c.Answers {
		a = strings.TrimSpace(a)
		key := normalize(a)
		if key == "" || seen[key] || utf8.RuneCountInString(a) > 512 {
			return q, false
		}
		seen[key] = true
		q.PossibleAnswers = append(q.PossibleAnswers, entity.PossibleAnswer{Content: a, Choice: entity.PossibleAnswerChoice(i + 1)})
	}
	return q, true
}

const schema = `{"type":"array","items":{"type":"object",
 "required":["category","difficulty","content","answers","correct_choice"],
 "properties":{
 "category":{"type":"string","enum":["tech","history","sports"]},
 "difficulty":{"type":"integer","minimum":1,"maximum":3},
 "content":{"type":"string"},
 "answers":{"type":"array","minItems":4,"maxItems":4,"items":{"type":"string"}},
 "correct_choice":{"type":"integer","minimum":1,"maximum":4}
 }}}`

var transient = errors.New("temporary Gemini failure")

type gemini struct {
	client *http.Client
	models []string
	key    string
}

func (g gemini) generate(ctx context.Context, model string, cat entity.Category, n int) ([]candidate, error) {
	prompt := fmt.Sprintf("Write %d diverse English trivia questions in category %s. Use varied subtopics and stable facts. Give four distinct plausible answers with exactly one unambiguous correct answer. correct_choice is its 1-based position. Difficulty 1 easy through 3 hard.", n, cat)
	config := map[string]any{"responseMimeType": "application/json", "responseJsonSchema": json.RawMessage(schema)}
	config["thinkingConfig"] = map[string]string{"thinkingLevel": "low"}
	if strings.HasPrefix(model, "gemma-") {
		prompt += " Return only a JSON array matching this schema: " + schema
		config = map[string]any{}
	}
	body, err := json.Marshal(map[string]any{
		"contents":         []any{map[string]any{"parts": []any{map[string]string{"text": prompt}}}},
		"generationConfig": config,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://generativelanguage.googleapis.com/v1beta/models/"+model+":generateContent", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.key)
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: transport: %v", transient, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: HTTP %d", transient, resp.StatusCode)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: HTTP %d, read error: %v", transient, resp.StatusCode, err)
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusRequestTimeout {
		return nil, fmt.Errorf("%w: HTTP %d", transient, resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Gemini returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string
					Thought bool
				}
			}
		}
	}
	if json.Unmarshal(data, &result) != nil || len(result.Candidates) == 0 {
		return nil, fmt.Errorf("%w: missing candidates", transient)
	}
	var output strings.Builder
	for _, part := range result.Candidates[0].Content.Parts {
		if !part.Thought {
			output.WriteString(part.Text)
		}
	}
	var batch []candidate
	raw := strings.TrimSpace(output.String())
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimSuffix(raw, "```")
	if json.Unmarshal([]byte(raw), &batch) != nil || len(batch) == 0 {
		return nil, fmt.Errorf("%w: invalid question array", transient)
	}
	return batch, nil
}
