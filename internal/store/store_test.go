package store

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func open(t *testing.T) (*DB, string) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db, path
}

func TestMigrationsRunOnce(t *testing.T) {
	db, path := open(t)
	_, err := db.EnsureDocument("a.md")
	require.NoError(t, err)
	require.NoError(t, db.Close())

	again, err := Open(path)
	require.NoError(t, err)
	defer again.Close()
	ok, err := again.HasDocument("a.md")
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestDocuments(t *testing.T) {
	db, _ := open(t)
	d, err := db.EnsureDocument("dir/a.md")
	require.NoError(t, err)
	same, err := db.EnsureDocument("dir/a.md")
	require.NoError(t, err)
	assert.Equal(t, d.ID, same.ID)

	require.NoError(t, db.MarkDeleted(d.ID))
	gone, err := db.Document(d.ID)
	require.NoError(t, err)
	assert.True(t, gone.Deleted)

	back, err := db.EnsureDocument("dir/a.md")
	require.NoError(t, err)
	assert.False(t, back.Deleted)
	assert.Equal(t, d.ID, back.ID)

	ok, err := db.HasDocument("other.md")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestOpsAndSnapshot(t *testing.T) {
	db, _ := open(t)
	d, err := db.EnsureDocument("a.md")
	require.NoError(t, err)
	for seq := int64(1); seq <= 4; seq++ {
		require.NoError(t, db.AppendOps(d.ID, seq, []byte{byte(seq)}))
	}
	batches, err := db.OpsAfter(d.ID, 2)
	require.NoError(t, err)
	assert.Equal(t, []OpBatch{{3, []byte{3}}, {4, []byte{4}}}, batches)

	require.NoError(t, db.SaveSnapshot(d.ID, 3, []byte("state")))
	d, err = db.Document(d.ID)
	require.NoError(t, err)
	assert.Equal(t, []byte("state"), d.State)
	assert.Equal(t, int64(3), d.Seq)
	batches, err = db.OpsAfter(d.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, []OpBatch{{4, []byte{4}}}, batches)
}

func TestVersions(t *testing.T) {
	db, _ := open(t)
	d, err := db.EnsureDocument("a.md")
	require.NoError(t, err)
	_, ok, err := db.LatestVersion(d.ID)
	require.NoError(t, err)
	assert.False(t, ok)

	id, err := db.InsertVersion(Version{DocumentID: d.ID, Content: "one", Hash: "h1", Author: "agent", StartedAt: 1, EndedAt: 1})
	require.NoError(t, err)
	require.NoError(t, db.ExtendVersion(id, "one two", "h2", 5))
	require.NoError(t, db.PinVersion(id))

	v, ok, err := db.LatestVersion(d.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, Version{ID: id, DocumentID: d.ID, Content: "one two", Hash: "h2", Author: "agent", Pinned: true, StartedAt: 1, EndedAt: 5}, v)

	list, err := db.Versions(d.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Empty(t, list[0].Content, "listing leaves content out")
}

func TestThreads(t *testing.T) {
	db, _ := open(t)
	d, err := db.EnsureDocument("a.md")
	require.NoError(t, err)
	v, err := db.InsertVersion(Version{DocumentID: d.ID, Author: "agent"})
	require.NoError(t, err)

	id, err := db.CreateThread(Thread{DocumentID: d.ID, CreatedVersionID: v, Quote: "q", StartPos: "s", EndPos: "e"})
	require.NoError(t, err)
	_, err = db.AddMessage(id, "user", "first")
	require.NoError(t, err)
	_, err = db.AddMessage(id, "agent", "second")
	require.NoError(t, err)

	msgs, err := db.Messages(id)
	require.NoError(t, err)
	require.Len(t, msgs, 2)
	assert.Equal(t, []string{"first", "second"}, []string{msgs[0].Body, msgs[1].Body})

	require.NoError(t, db.SetAnchor(id, "s2", "e2", true))
	require.NoError(t, db.Resolve(id, v))
	th, err := db.Thread(id)
	require.NoError(t, err)
	assert.Equal(t, StatusResolved, th.Status)
	assert.Equal(t, &v, th.ResolvedVersionID)
	assert.True(t, th.Outdated)
	assert.Equal(t, "s2", th.StartPos)

	require.NoError(t, db.Reopen(id))
	th, err = db.Thread(id)
	require.NoError(t, err)
	assert.Equal(t, StatusOpen, th.Status)
	assert.Nil(t, th.ResolvedVersionID)

	list, err := db.DocumentThreads(d.ID)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}
