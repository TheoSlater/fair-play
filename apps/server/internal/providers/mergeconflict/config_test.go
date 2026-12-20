package mergeconflict

import "testing"

func TestACustomCatalogueMapsItsOwnFieldsAndService(t *testing.T) {
	cfg := Config{Origin: "https://recordings.example.com", Name: "Office Tapes", Service: "office-tapes",
		Collection: "tapes", Fields: map[string]string{"title": "name", "duration": "seconds", "published": "live",
			"recordedAt": "made", "audio": "file", "kind": "", "tags": "", "note": ""}}
	raw := map[string]any{"id": "abcdefghijklmno", "collectionId": "anything", "name": "Demo", "seconds": 61.0,
		"live": true, "made": "2026-11-02 10:00:00Z", "file": "demo_abc123.mp3"}
	r, err := cfg.Normalise(raw)
	if err != nil {
		t.Fatal(err)
	}
	track := r.Public()
	if track["service"] != "office-tapes" || track["uri"] != "office-tapes://tapes/abcdefghijklmno" || track["artist"] != "Office Tapes" {
		t.Fatalf("track %v", track)
	}
	if id, err := cfg.RecordingID("office-tapes://tapes/abcdefghijklmno"); err != nil || id != "abcdefghijklmno" {
		t.Fatalf("id %q %v", id, err)
	}
	if _, err := cfg.RecordingID("merge-conflict://sessions/abcdefghijklmno"); err == nil {
		t.Fatal("accepted another catalogue's recording")
	}
	if _, err := MergeConflict("", 0).Normalise(map[string]any{"id": "abcdefghijklmno", "collectionId": Collection,
		"title": "x", "kind": "rehearsal", "published": true, "recordedAt": "2026-11-02 10:00:00Z", "durationSeconds": 5.0}); err == nil {
		t.Fatal("the preset accepted a kind outside session and cut")
	}
}
