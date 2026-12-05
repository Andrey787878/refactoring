package dto

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetakeCreationRequestsKeepFlatJSON(t *testing.T) {
	const schedule = `"discipline_id":"11111111-1111-1111-1111-111111111111","kind":"commission","building":"A","room":"101","scheduled_at":"2030-01-02T03:04:05Z","duration_minutes":90,"notes":"Bring ID"`

	t.Run("direct creation", func(t *testing.T) {
		input := `{` + schedule + `}`
		var request CreateRetakeRequest
		require.NoError(t, json.Unmarshal([]byte(input), &request))
		require.Equal(t, "commission", request.Kind)
		require.Equal(t, int32(90), request.DurationMinutes)
		result, err := json.Marshal(request)
		require.NoError(t, err)
		require.JSONEq(t, input, string(result))
	})

	t.Run("teacher request keeps its extra fields", func(t *testing.T) {
		input := `{` + schedule + `,"proposed_slots":["2030-01-02T03:04:05Z"],"reason":"New date","student_debt_ids":["22222222-2222-2222-2222-222222222222"],"teacher_ids":["33333333-3333-3333-3333-333333333333"]}`
		var request SubmitRetakeRequestBody
		require.NoError(t, json.Unmarshal([]byte(input), &request))
		require.Equal(t, "101", request.Room)
		require.Len(t, request.ProposedSlots, 1)
		result, err := json.Marshal(request)
		require.NoError(t, err)
		require.JSONEq(t, input, string(result))
	})
}
