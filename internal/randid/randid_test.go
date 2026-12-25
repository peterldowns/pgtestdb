package randid_test

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/peterldowns/testy/assert"
	"github.com/peterldowns/testy/check"

	"github.com/peterldowns/pgtestdb/internal/randid"
)

func TestNew(t *testing.T) {
	t.Parallel()
	id1, err := randid.New()
	assert.Nil(t, err)
	id2, err := randid.New()
	assert.Nil(t, err)

	check.Equal(t, randid.NumBytes*2, len(id1))
	check.NotEqual(t, id1, id2)

	decoded, err := hex.DecodeString(id1)
	assert.Nil(t, err)
	check.Equal(t, randid.NumBytes, len(decoded))

	// Verify PostgreSQL identifier length budget: "testdb_tpl_<32>_inst_<12>" <= 63 bytes.
	fullName := "testdb_tpl_" + strings.Repeat("a", 32) + "_inst_" + id1
	check.True(t, len(fullName) <= 63)
}

func TestPrefixed(t *testing.T) {
	t.Parallel()
	got, err := randid.Prefixed("test")
	assert.Nil(t, err)
	check.True(t, strings.HasPrefix(got, "test_"))
	check.False(t, strings.HasPrefix(got, "test__"))
	check.Equal(t, len("test_")+randid.NumBytes*2, len(got))
}
