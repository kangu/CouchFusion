package jobs

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The managed store persists the same payload returned by GET /jobs/{id}.
// In particular an event may have a stream instead of a level.
func TestManagedSnapshotRoundTrip(t *testing.T) {
	for _, payload := range []string{
		`{"id":"a","type":"release.deploy","status":"queued","createdAt":"2026-10-29T12:00:00Z","events":[]}`,
		`{"id":"b","type":"llm.request","workspaceId":"w","siteId":"demo","status":"failed","createdAt":"2026-10-29T12:00:00.123Z","completedAt":"2026-10-29T12:00:05Z","events":[{"id":1,"code":"run","time":"2026-10-29T12:00:01Z","text":"fixture","stream":"stderr"}],"result":{"changedFiles":["a.vue"],"operations":[{"n":1}]},"error":{"code":"conflict","message":"busy","fields":{"activeJobId":"two"}}}`,
	} {
		var job Snapshot
		if err := json.Unmarshal([]byte(payload), &job); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(job)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if err = json.Unmarshal(encoded, &got); err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal([]byte(payload), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("job %s lost managed fields or changed omissions: %s", job.ID, encoded)
		}
	}
}
