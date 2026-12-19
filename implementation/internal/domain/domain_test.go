package domain_test

import (
	"encoding/json"
	"testing"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

func TestPlaceholderPrimitives(t *testing.T) {
	id := domain.ID("0190f0e0-0000-7000-8000-000000000001")
	ver := domain.Version(7)
	code := domain.ProblemCode("not_found")
	testutil.RequireEqual(t, string(id), "0190f0e0-0000-7000-8000-000000000001", "id")
	testutil.Require(t, ver > 0, "version")
	raw, err := json.Marshal(code)
	testutil.RequireNoError(t, err, "marshal problem code")
	testutil.RequireEqual(t, string(raw), `"not_found"`, "problem code json")
}
