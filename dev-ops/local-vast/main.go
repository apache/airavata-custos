// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License.  You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

// Command local-vast serves the part of the VAST VMS REST API the
// VAST-Provisioner calls, on a test cluster's file server. Folders become
// real directories whose owners resolve through NSS, as VMS resolves them
// through its directory provider; views become NFS exports and quotas are only recorded.
// Views and quotas persist in SQLite; views are exported again at startup.
package main

import (
	"cmp"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	_ "modernc.org/sqlite"
)

func main() {
	user, password, token := os.Getenv("VAST_USER"), os.Getenv("VAST_PASSWORD"), rand.Text()
	exportTo, options := os.Getenv("EXPORT_TO"), cmp.Or(os.Getenv("EXPORT_OPTIONS"), "rw,sync,no_subtree_check,root_squash")
	if user == "" || password == "" || exportTo == "" {
		log.Fatal("local-vast: VAST_USER, VAST_PASSWORD and EXPORT_TO are required")
	}
	db, err := openStore(cmp.Or(os.Getenv("DB"), "/var/lib/local-vast/local-vast.db"))
	if err != nil {
		log.Fatal("local-vast: ", err)
	}
	if err := restoreViews(db, exportTo, options); err != nil {
		log.Fatal("local-vast: ", err)
	}
	authed := func(h func(r *http.Request, body []byte) (any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var body json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&body)
			if r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, "token not valid", http.StatusForbidden)
			} else if out, err := h(r, body); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
			} else if out != nil {
				_ = json.NewEncoder(w).Encode(out)
			}
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/token/", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Username, Password string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b.Username != user || b.Password != password {
			http.Error(w, "authentication failed", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"access": token})
	})
	mux.HandleFunc("POST /api/folders/create_folder/", authed(func(_ *http.Request, body []byte) (any, error) { return nil, createFolder(body) }))
	mux.HandleFunc("POST /api/folders/stat_path/", authed(func(_ *http.Request, body []byte) (any, error) {
		var b struct{ Path string }
		_ = json.Unmarshal(body, &b)
		fi, err := os.Stat(b.Path)
		if err != nil {
			return nil, err
		}
		st := fi.Sys().(*syscall.Stat_t)
		return map[string]any{"owning_uid": st.Uid, "owning_gid": st.Gid, "is_directory": fi.IsDir()}, nil
	}))
	// A temp folder per delete lets the same path be deleted again at once.
	mux.HandleFunc("DELETE /api/folders/delete_folder/", authed(func(_ *http.Request, body []byte) (any, error) {
		var b struct{ Path string }
		_ = json.Unmarshal(body, &b)
		out, err := exec.Command("findmnt", "-no", "TARGET", "--target", b.Path).Output()
		mount := strings.TrimSpace(string(out))
		if err != nil || mount == "" {
			return nil, fmt.Errorf("no mount for %s: %v", b.Path, err)
		}
		trash := filepath.Join(mount, ".vast_trash")
		if err := os.MkdirAll(trash, 0o700); err != nil {
			return nil, err
		}
		dir, err := os.MkdirTemp(trash, "")
		if err != nil {
			return nil, err
		}
		if err := os.Rename(b.Path, filepath.Join(dir, filepath.Base(b.Path))); err != nil {
			return nil, errors.Join(err, os.Remove(dir))
		}
		go func() { log.Printf("local-vast: removing %s: %v", b.Path, os.RemoveAll(dir)) }()
		return nil, nil
	}))
	mux.HandleFunc("POST /api/quotas/", authed(func(_ *http.Request, body []byte) (any, error) {
		var q map[string]any
		_ = json.Unmarshal(body, &q)
		q["tenant_id"] = cmp.Or(q["tenant_id"], any(1))
		js, _ := json.Marshal(q)
		res, err := db.Exec("INSERT INTO quotas (body) VALUES (?)", js)
		if err != nil {
			return nil, err
		}
		q["id"], err = res.LastInsertId()
		return q, err
	}))
	mux.HandleFunc("GET /api/quotas/", authed(func(r *http.Request, _ []byte) (any, error) {
		rows, err := db.Query("SELECT id, body FROM quotas ORDER BY id")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		found := []map[string]any{}
		for rows.Next() {
			var id int64
			var js []byte
			var q map[string]any
			if err := rows.Scan(&id, &js); err != nil {
				return nil, err
			}
			_ = json.Unmarshal(js, &q)
			if q["id"] = id; matches(r, q) {
				found = append(found, q)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		for _, q := range found {
			q["used_capacity"] = used(fmt.Sprint(q["path"]))
		}
		return found, nil
	}))
	mux.HandleFunc("DELETE /api/quotas/{id}/", authed(func(r *http.Request, _ []byte) (any, error) {
		_, err := db.Exec("DELETE FROM quotas WHERE id = ?", r.PathValue("id"))
		return nil, err
	}))
	// Views are NFS exports to EXPORT_TO, identified by their directory's inode; the store only remembers their paths.
	mux.HandleFunc("POST /api/views/", authed(func(_ *http.Request, body []byte) (any, error) {
		var b struct{ Path string }
		_ = json.Unmarshal(body, &b)
		if !filepath.IsAbs(b.Path) {
			return nil, fmt.Errorf("view path %q is not absolute", b.Path)
		}
		path := filepath.Clean(b.Path) // as exportfs -s reports it, so DELETE finds the row
		if _, err := exportfs("-o", options, exportTo+":"+path); err != nil {
			return nil, err
		}
		_, err := db.Exec("INSERT OR IGNORE INTO views (path) VALUES (?)", path)
		return nil, err
	}))
	mux.HandleFunc("GET /api/views/", authed(func(r *http.Request, _ []byte) (any, error) {
		vs, err := views()
		return slices.DeleteFunc(vs, func(v map[string]any) bool { return !matches(r, v) }), err
	}))
	mux.HandleFunc("DELETE /api/views/{id}/", authed(func(r *http.Request, _ []byte) (any, error) {
		vs, err := views()
		i := slices.IndexFunc(vs, func(v map[string]any) bool { return fmt.Sprint(v["id"]) == r.PathValue("id") })
		if err != nil || i < 0 {
			return nil, cmp.Or(err, fmt.Errorf("no view %s", r.PathValue("id")))
		}
		// The row goes first, so a failed unexport leaves no row to restore and a retry finds the export again.
		path := vs[i]["path"].(string)
		if _, err := db.Exec("DELETE FROM views WHERE path = ?", path); err != nil {
			return nil, err
		}
		_, err = exportfs("-u", exportTo+":"+path)
		return nil, err
	}))
	// Every policy name exists here, so the connector's startup check passes.
	mux.HandleFunc("GET /api/viewpolicies/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "token not valid", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "name": r.URL.Query().Get("name")}})
	})
	log.Fatal(http.ListenAndServe(os.Getenv("LISTEN"), mux))
}

func openStore(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS views (path TEXT PRIMARY KEY);
		CREATE TABLE IF NOT EXISTS quotas (id INTEGER PRIMARY KEY AUTOINCREMENT, body TEXT NOT NULL)`)
	return db, err
}

// restoreViews exports every stored view; one whose directory is gone is logged and kept.
func restoreViews(db *sql.DB, exportTo, options string) error {
	rows, err := db.Query("SELECT path FROM views")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return err
		}
		if _, err := exportfs("-o", options, exportTo+":"+p); err != nil {
			log.Printf("local-vast: view %s not restored: %v", p, err)
		}
	}
	return rows.Err()
}

func createFolder(body []byte) error {
	var b struct {
		Path, User, Group string
		Mode              string `json:"create_dir_mode"`
	}
	_ = json.Unmarshal(body, &b)
	uid, err := getent("passwd", b.User)
	if err != nil {
		return errors.New("Couldn't find user " + b.User)
	}
	gid, err := getent("group", b.Group)
	if err != nil {
		return errors.New("Couldn't find group " + b.Group)
	}
	mode, _ := strconv.ParseUint(b.Mode, 8, 32)
	// Chmod after Mkdir, since Mkdir is subject to the umask and drops setgid.
	if err := os.Mkdir(b.Path, 0o700); err != nil {
		return err
	}
	return errors.Join(os.Chown(b.Path, uid, gid), syscall.Chmod(b.Path, uint32(mode)))
}

func getent(db, name string) (int, error) {
	out, err := exec.Command("getent", db, name).Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.Split(string(out), ":")[2])
}

func views() ([]map[string]any, error) {
	out, err := exportfs("-s")
	vs := []map[string]any{}
	for line := range strings.Lines(out) {
		path, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if fi, err := os.Stat(path); err == nil {
			vs = append(vs, map[string]any{"id": fi.Sys().(*syscall.Stat_t).Ino, "path": path, "tenant_id": 1, "protocols": []string{"NFS"}, "policy": "local"})
		}
	}
	return vs, err
}

func used(path string) int64 {
	var n int64
	_ = filepath.Walk(path, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

func matches(r *http.Request, e map[string]any) bool {
	for k, v := range r.URL.Query() {
		if fmt.Sprint(e[k]) != v[0] {
			return false
		}
	}
	return true
}

func exportfs(args ...string) (string, error) {
	out, err := exec.Command("exportfs", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("exportfs: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}
