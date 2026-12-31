package interaction_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/interaction"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestWithdrawal(t *testing.T) {
	r := question("question")
	answer := message("reply", "01T10:00")
	answer.ReplyTo = r.Ask.Versions[0].Origin.ID
	answer.Versions = append(answer.Versions, interaction.Version{Origin: origin("reply", "2", "02T10:00"), Previous: answer.Versions[0].Origin.ID, Access: interaction.Metadata, Withdrawn: true})
	r.Replies = []interaction.Message{answer}
	r.Ask.Versions = append(r.Ask.Versions, interaction.Version{Origin: origin("question", "2", "03T10:00"), Previous: r.Ask.Versions[0].Origin.ID, Access: interaction.Metadata, Withdrawn: true})
	idx := open(t, questions(r))
	for _, tc := range []struct {
		at   string
		want interaction.AnswerState
	}{
		{"01T09:00", interaction.Unanswered},
		{"01T10:00", interaction.Answered},
		{"02T10:00", interaction.RepliesWithdrawn},
		{"03T10:00", interaction.QuestionWithdrawn},
	} {
		q := query
		q.AsOf = pub(tc.at).At.Time()
		out, err := idx.Questions(t.Context(), q)
		if err != nil || len(out.Records) != 1 || out.Records[0].Value.State != tc.want {
			t.Fatal(tc, err, out)
		}
	}
	r.Replies[0].Versions[1].Access = interaction.Restricted
	if _, err := read(t, false, questions(r)); !errors.Is(err, model.ErrData) {
		t.Fatal(err)
	}
	r.Replies[0].Versions[1].Withdrawn = false
	r.Ask.Versions = r.Ask.Versions[:1]
	out, err := open(t, questions(r)).Questions(t.Context(), query)
	if !errors.Is(err, model.ErrUnauthorized) || len(out.Records) != 1 || out.Records[0].Value.State != interaction.Answered {
		t.Fatal(err, out)
	}
}
