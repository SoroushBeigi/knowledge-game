package main

import "testing"

func TestQuestionValidation(t *testing.T) {
	item := candidate{Category: "tech", Content: " Test? ", Answers: []string{"A", "B", "C", "D"}, Correct: 4, Difficulty: 2}
	q, ok := item.question("tech")
	if !ok || q.Content != "Test?" || q.PossibleAnswers[3].Choice != q.CorrectChoice {
		t.Fatal(q)
	}
	if _, ok = item.question("history"); ok {
		t.Fatal("accepted wrong category")
	}
	item.Answers[3] = " a "
	if _, ok = item.question("tech"); ok {
		t.Fatal("accepted duplicate choices")
	}
	item.Answers[3] = "D"
	item.Correct = 0
	if _, ok = item.question("tech"); ok {
		t.Fatal("accepted zero-based answer")
	}
}
