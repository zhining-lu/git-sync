package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

const (
	bucketRefs      = "refs"
	bucketConflicts = "conflicts"
	bucketRuns      = "runs"
	bucketLastRun   = "lastrun"
	bucketMeta      = "meta"

	maxRunsPerRepo = 30
)

// RefState 记录某条 ref 上一次成功同步时的“基线”：
// 源端当时的值、以及我们写进目标端的值（正常等于源端 SHA）。
type RefState struct {
	SourceSHA string `json:"source_sha"`
	TargetSHA string `json:"target_sha"`
	SyncedAt  string `json:"synced_at"`
}

// Conflict 是目标端偏离基线、需要人工决定的一条记录。
type Conflict struct {
	Ref        string `json:"ref"`
	SourceSHA  string `json:"source_sha"` // 源端当前值；源端删除该 ref 时为空
	TargetSHA  string `json:"target_sha"` // 目标端当前值
	BaseSHA    string `json:"base_sha"`   // 上次成功同步时的值
	Kind       string `json:"kind"`       // diverged | first_sync | tag_rewrite | delete | force_push
	Message    string `json:"message"`
	Status     string `json:"status"` // open | ignored | overwrite
	DetectedAt string `json:"detected_at"`
}

type RunRecord struct {
	ID         string `json:"id"`
	RepoID     string `json:"repo_id"`
	Trigger    string `json:"trigger"` // manual | schedule | start | retry | resolve
	StartedAt  string `json:"started_at"`
	EndedAt    string `json:"ended_at"`
	DurationMs int64  `json:"duration_ms"`
	Status     string `json:"status"` // success | failed
	Summary    string `json:"summary"`
	Error      string `json:"error,omitempty"`
	Created    int    `json:"created"`
	Updated    int    `json:"updated"`
	Deleted    int    `json:"deleted"`
	Conflicts  int    `json:"conflicts"`
}

type Store struct {
	db *bolt.DB
}

func OpenStore(path string) (*Store, error) {
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: 900 * time.Millisecond})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	err = db.Update(func(tx *bolt.Tx) error {
		for _, b := range []string{bucketRefs, bucketConflicts, bucketRuns, bucketLastRun, bucketMeta} {
			if _, err := tx.CreateBucketIfNotExists([]byte(b)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func stateKey(repo, ref string) []byte { return []byte(repo + "\x00" + ref) }

func nowStr() string { return time.Now().Format(time.RFC3339) }

func (s *Store) scan(bucket, prefix string, fn func(key, val []byte) error) error {
	return s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return nil
		}
		p := []byte(prefix)
		c := b.Cursor()
		for k, v := c.Seek(p); k != nil && bytes.HasPrefix(k, p); k, v = c.Next() {
			if err := fn(k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ListRefs(repo string) (map[string]RefState, error) {
	out := map[string]RefState{}
	prefix := repo + "\x00"
	err := s.scan(bucketRefs, prefix, func(k, v []byte) error {
		var rs RefState
		if err := json.Unmarshal(v, &rs); err != nil {
			return nil
		}
		out[strings.TrimPrefix(string(k), prefix)] = rs
		return nil
	})
	return out, err
}

func (s *Store) ListConflicts(repo string) (map[string]Conflict, error) {
	out := map[string]Conflict{}
	prefix := repo + "\x00"
	err := s.scan(bucketConflicts, prefix, func(k, v []byte) error {
		var c Conflict
		if err := json.Unmarshal(v, &c); err != nil {
			return nil
		}
		out[strings.TrimPrefix(string(k), prefix)] = c
		return nil
	})
	return out, err
}

func (s *Store) GetConflict(repo, ref string) (Conflict, bool) {
	var c Conflict
	ok := false
	_ = s.db.View(func(tx *bolt.Tx) error {
		v := tx.Bucket([]byte(bucketConflicts)).Get(stateKey(repo, ref))
		if v != nil && json.Unmarshal(v, &c) == nil {
			ok = true
		}
		return nil
	})
	return c, ok
}

func (s *Store) PutConflict(repo string, c Conflict) error {
	b, _ := json.Marshal(c)
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketConflicts)).Put(stateKey(repo, c.Ref), b)
	})
}

func (s *Store) DeleteConflict(repo, ref string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketConflicts)).Delete(stateKey(repo, ref))
	})
}

// ApplyState 在一次事务里落盘：ref 基线增删、冲突增删。
func (s *Store) ApplyState(repo string, upsert map[string]RefState, delRefs []string, confs map[string]Conflict, delConfs []string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		rb := tx.Bucket([]byte(bucketRefs))
		cb := tx.Bucket([]byte(bucketConflicts))
		for ref, v := range upsert {
			b, _ := json.Marshal(v)
			if err := rb.Put(stateKey(repo, ref), b); err != nil {
				return err
			}
		}
		for _, ref := range delRefs {
			if err := rb.Delete(stateKey(repo, ref)); err != nil {
				return err
			}
		}
		for ref, c := range confs {
			b, _ := json.Marshal(c)
			if err := cb.Put(stateKey(repo, ref), b); err != nil {
				return err
			}
		}
		for _, ref := range delConfs {
			if err := cb.Delete(stateKey(repo, ref)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) SaveRun(run *RunRecord) error {
	b, _ := json.Marshal(run)
	return s.db.Update(func(tx *bolt.Tx) error {
		runs := tx.Bucket([]byte(bucketRuns))
		key := []byte(fmt.Sprintf("%s\x00%020d", run.RepoID, time.Now().UnixNano()))
		if err := runs.Put(key, b); err != nil {
			return err
		}
		// 只保留最近 maxRunsPerRepo 条
		prefix := []byte(run.RepoID + "\x00")
		c := runs.Cursor()
		var keys [][]byte
		for k, _ := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, _ = c.Next() {
			cp := make([]byte, len(k))
			copy(cp, k)
			keys = append(keys, cp)
		}
		for len(keys) > maxRunsPerRepo {
			if err := runs.Delete(keys[0]); err != nil {
				return err
			}
			keys = keys[1:]
		}
		if err := tx.Bucket([]byte(bucketLastRun)).Put([]byte(run.RepoID), b); err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) LastRun(repo string) *RunRecord {
	var run *RunRecord
	_ = s.db.View(func(tx *bolt.Tx) error {
		v := tx.Bucket([]byte(bucketLastRun)).Get([]byte(repo))
		if v != nil {
			var r RunRecord
			if json.Unmarshal(v, &r) == nil {
				run = &r
			}
		}
		return nil
	})
	return run
}

func (s *Store) ListRuns(repo string, limit int) []RunRecord {
	out := []RunRecord{}
	_ = s.scan(bucketRuns, repo+"\x00", func(k, v []byte) error {
		var r RunRecord
		if json.Unmarshal(v, &r) == nil {
			out = append(out, r)
		}
		return nil
	})
	// key 以纳秒时间戳为零填充前缀，字典序即时间序，倒序就是最近的在前
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Store) DeleteRepoState(repo string) error {
	prefix := []byte(repo + "\x00")
	return s.db.Update(func(tx *bolt.Tx) error {
		for _, b := range []string{bucketRefs, bucketConflicts, bucketRuns} {
			bk := tx.Bucket([]byte(b))
			c := bk.Cursor()
			var keys [][]byte
			for k, _ := c.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, _ = c.Next() {
				cp := make([]byte, len(k))
				copy(cp, k)
				keys = append(keys, cp)
			}
			for _, k := range keys {
				if err := bk.Delete(k); err != nil {
					return err
				}
			}
		}
		return tx.Bucket([]byte(bucketLastRun)).Delete([]byte(repo))
	})
}

func (s *Store) CountRefs(repo string) int {
	n, _ := s.ListRefs(repo)
	return len(n)
}

func (s *Store) CountAllRefs() int {
	total := 0
	_ = s.scan(bucketRefs, "", func(k, v []byte) error {
		total++
		return nil
	})
	return total
}

func (s *Store) GetMeta(key string) string {
	var out string
	_ = s.db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket([]byte(bucketMeta)).Get([]byte(key)); v != nil {
			out = string(v)
		}
		return nil
	})
	return out
}

func (s *Store) SetMeta(key, val string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketMeta)).Put([]byte(key), []byte(val))
	})
}
