package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	_ "modernc.org/sqlite"
)

// SeriesRecord represents a manga stored in the local library.
type SeriesRecord struct {
	ID          int64
	SourceID    int64
	URL         string
	Title       string
	InLibrary   bool
	UnreadCount int
	Manga       host.Manga
	Chapters    []host.Chapter
	UpdatedAt   int64
}

// ProgressRecord tracks reading progress for a chapter.
type ProgressRecord struct {
	SeriesID   int64
	ChapterURL string
	PageIndex  int
	Completed  bool
	ReadAt     int64
}

// ExtensionRecord stores an installed local extension JAR and its verified signing key.
type ExtensionRecord struct {
	Package    string
	Name       string
	Version    string
	JarPath    string
	SigningKey string
}

// RepoRecord stores a user-added Mihon/Tachiyomi extension repository URL.
type RepoRecord struct {
	URL        string
	Name       string
	SigningKey string
}

// HistoryEntry joins recent reading progress with series metadata.
type HistoryEntry struct {
	SeriesID   int64
	SourceID   int64
	Title      string
	ChapterURL string
	PageIndex  int
	ReadAt     int64
}

// DB wraps the local SQLite database.
type DB struct {
	sql *sql.DB
}

// Open initializes the SQLite database and applies core tables.
func Open(path string) (*DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON;`); err != nil {
		_ = db.Close()
		return nil, err
	}

	d := &DB{sql: db}
	if err := d.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) Close() error {
	return d.sql.Close()
}

func (d *DB) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS repos (
	url         TEXT PRIMARY KEY,
	name        TEXT NOT NULL DEFAULT '',
	signing_key TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS extensions (
	package     TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	version     TEXT NOT NULL,
	jar_path    TEXT NOT NULL,
	signing_key TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS series (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	source_id     INTEGER NOT NULL,
	url           TEXT NOT NULL,
	title         TEXT NOT NULL,
	in_library    INTEGER NOT NULL DEFAULT 0,
	body_json     TEXT NOT NULL,
	chapters_json TEXT NOT NULL DEFAULT '[]',
	updated_at    INTEGER NOT NULL DEFAULT 0,
	UNIQUE(source_id, url)
);

CREATE TABLE IF NOT EXISTS chapter_progress (
	series_id   INTEGER NOT NULL,
	chapter_url TEXT NOT NULL,
	page_index  INTEGER NOT NULL DEFAULT 0,
	completed   INTEGER NOT NULL DEFAULT 0,
	read_at     INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (series_id, chapter_url),
	FOREIGN KEY (series_id) REFERENCES series(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS hidden_scanlators (
	series_id INTEGER NOT NULL,
	scanlator TEXT NOT NULL,
	PRIMARY KEY (series_id, scanlator),
	FOREIGN KEY (series_id) REFERENCES series(id) ON DELETE CASCADE
);
`
	_, err := d.sql.Exec(schema)
	return err
}

// UpsertSeries saves or updates a manga and its chapters, returning the series ID.
func (d *DB) UpsertSeries(sourceID int64, m host.Manga, chapters []host.Chapter, inLibrary *bool) (int64, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return 0, err
	}
	chJSON, err := json.Marshal(chapters)
	if err != nil {
		return 0, err
	}
	now := time.Now().Unix()

	var existingID int64
	var existingLib int
	err = d.sql.QueryRow(`SELECT id, in_library FROM series WHERE source_id = ? AND url = ?`, sourceID, m.URL).Scan(&existingID, &existingLib)
	if errors.Is(err, sql.ErrNoRows) {
		libVal := 0
		if inLibrary != nil && *inLibrary {
			libVal = 1
		}
		res, err := d.sql.Exec(
			`INSERT INTO series (source_id, url, title, in_library, body_json, chapters_json, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sourceID, m.URL, m.Title, libVal, string(body), string(chJSON), now,
		)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	if err != nil {
		return 0, err
	}

	libVal := existingLib
	if inLibrary != nil {
		if *inLibrary {
			libVal = 1
		} else {
			libVal = 0
		}
	}

	if chapters == nil {
		_, err = d.sql.Exec(
			`UPDATE series SET title = ?, in_library = ?, body_json = ?, updated_at = ? WHERE id = ?`,
			m.Title, libVal, string(body), now, existingID,
		)
	} else {
		_, err = d.sql.Exec(
			`UPDATE series SET title = ?, in_library = ?, body_json = ?, chapters_json = ?, updated_at = ? WHERE id = ?`,
			m.Title, libVal, string(body), string(chJSON), now, existingID,
		)
	}
	return existingID, err
}

// ListLibrary returns all series currently in the user's library along with unread counts.
func (d *DB) ListLibrary() ([]SeriesRecord, error) {
	rows, err := d.sql.Query(`
SELECT s.id, s.source_id, s.url, s.title, s.in_library, s.body_json, s.chapters_json, s.updated_at,
       (SELECT COUNT(*) FROM chapter_progress p WHERE p.series_id = s.id AND p.completed = 1) AS read_count
FROM series s
WHERE s.in_library = 1
ORDER BY s.updated_at DESC, s.title ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SeriesRecord
	for rows.Next() {
		var rec SeriesRecord
		var inLib, readCount int
		var bodyJSON, chaptersJSON string
		if err := rows.Scan(&rec.ID, &rec.SourceID, &rec.URL, &rec.Title, &inLib, &bodyJSON, &chaptersJSON, &rec.UpdatedAt, &readCount); err != nil {
			return nil, err
		}
		rec.InLibrary = inLib == 1
		_ = json.Unmarshal([]byte(bodyJSON), &rec.Manga)
		_ = json.Unmarshal([]byte(chaptersJSON), &rec.Chapters)
		if unread := len(rec.Chapters) - readCount; unread > 0 {
			rec.UnreadCount = unread
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ListAllSeries returns every series known to the database (library members and non-library browse/history entries).
func (d *DB) ListAllSeries() ([]SeriesRecord, error) {
	rows, err := d.sql.Query(`
SELECT s.id, s.source_id, s.url, s.title, s.in_library, s.body_json, s.chapters_json, s.updated_at,
       (SELECT COUNT(*) FROM chapter_progress p WHERE p.series_id = s.id AND p.completed = 1) AS read_count
FROM series s
ORDER BY s.updated_at DESC, s.title ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SeriesRecord
	for rows.Next() {
		var rec SeriesRecord
		var inLib, readCount int
		var bodyJSON, chaptersJSON string
		if err := rows.Scan(&rec.ID, &rec.SourceID, &rec.URL, &rec.Title, &inLib, &bodyJSON, &chaptersJSON, &rec.UpdatedAt, &readCount); err != nil {
			return nil, err
		}
		rec.InLibrary = inLib == 1
		_ = json.Unmarshal([]byte(bodyJSON), &rec.Manga)
		_ = json.Unmarshal([]byte(chaptersJSON), &rec.Chapters)
		if unread := len(rec.Chapters) - readCount; unread > 0 {
			rec.UnreadCount = unread
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetSeriesBySourceAndURL finds an already-known series by its source ID and manga URL.
func (d *DB) GetSeriesBySourceAndURL(sourceID int64, url string) (SeriesRecord, bool) {
	var id int64
	err := d.sql.QueryRow(`SELECT id FROM series WHERE source_id = ? AND url = ?`, sourceID, url).Scan(&id)
	if err != nil {
		return SeriesRecord{}, false
	}
	rec, err := d.GetSeries(id)
	return rec, err == nil
}

// SaveProgress persists the user's current reading position for a chapter.
func (d *DB) SaveProgress(seriesID int64, chapterURL string, pageIndex int, completed bool) error {
	comp := 0
	if completed {
		comp = 1
	}
	_, err := d.sql.Exec(`
INSERT INTO chapter_progress (series_id, chapter_url, page_index, completed, read_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(series_id, chapter_url) DO UPDATE SET
	page_index = excluded.page_index,
	completed = excluded.completed,
	read_at = excluded.read_at`,
		seriesID, chapterURL, pageIndex, comp, time.Now().Unix(),
	)
	return err
}

// MarkChaptersRead batch-updates completed state for a list of chapters in a series.
func (d *DB) MarkChaptersRead(seriesID int64, chapterURLs []string, completed bool) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	comp := 0
	if completed {
		comp = 1
	}
	for _, u := range chapterURLs {
		if _, err := tx.Exec(`
INSERT INTO chapter_progress (series_id, chapter_url, page_index, completed, read_at)
VALUES (?, ?, 0, ?, 0)
ON CONFLICT(series_id, chapter_url) DO UPDATE SET
	completed = excluded.completed`,
			seriesID, u, comp,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetProgress returns the saved reading progress map (chapterURL -> ProgressRecord) for a series.
func (d *DB) GetProgress(seriesID int64) (map[string]ProgressRecord, error) {
	rows, err := d.sql.Query(`SELECT chapter_url, page_index, completed, read_at FROM chapter_progress WHERE series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]ProgressRecord)
	for rows.Next() {
		var r ProgressRecord
		var comp int
		r.SeriesID = seriesID
		if err := rows.Scan(&r.ChapterURL, &r.PageIndex, &comp, &r.ReadAt); err != nil {
			return nil, err
		}
		r.Completed = comp == 1
		res[r.ChapterURL] = r
	}
	return res, rows.Err()
}

// SetScanlatorHidden hides or unhides a scanlator group for a specific series.
func (d *DB) SetScanlatorHidden(seriesID int64, scanlator string, hidden bool) error {
	if hidden {
		_, err := d.sql.Exec(`INSERT OR IGNORE INTO hidden_scanlators (series_id, scanlator) VALUES (?, ?)`, seriesID, scanlator)
		return err
	}
	_, err := d.sql.Exec(`DELETE FROM hidden_scanlators WHERE series_id = ? AND scanlator = ?`, seriesID, scanlator)
	return err
}

// ListHiddenScanlators returns the set of hidden scanlator names for a series.
func (d *DB) ListHiddenScanlators(seriesID int64) (map[string]bool, error) {
	rows, err := d.sql.Query(`SELECT scanlator FROM hidden_scanlators WHERE series_id = ?`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		res[name] = true
	}
	return res, rows.Err()
}

// ListHistory returns recently read chapters ordered by timestamp descending.
func (d *DB) ListHistory(limit int) ([]HistoryEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := d.sql.Query(`
SELECT p.series_id, s.source_id, s.title, p.chapter_url, p.page_index, p.read_at
FROM chapter_progress p
JOIN series s ON s.id = p.series_id
WHERE p.read_at > 0
ORDER BY p.read_at DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []HistoryEntry
	for rows.Next() {
		var e HistoryEntry
		if err := rows.Scan(&e.SeriesID, &e.SourceID, &e.Title, &e.ChapterURL, &e.PageIndex, &e.ReadAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteHistoryEntry removes one chapter from the reading history timeline without deleting the chapter itself.
func (d *DB) DeleteHistoryEntry(seriesID int64, chapterURL string) error {
	_, err := d.sql.Exec(`UPDATE chapter_progress SET read_at = 0 WHERE series_id = ? AND chapter_url = ?`, seriesID, chapterURL)
	return err
}

// ClearHistory clears all timestamps from the reading history timeline (progress completion flags are kept).
func (d *DB) ClearHistory() error {
	_, err := d.sql.Exec(`UPDATE chapter_progress SET read_at = 0 WHERE read_at <> 0`)
	return err
}

// ListAllProgress returns all chapter progress records grouped by series ID for library overview badges and bars.
func (d *DB) ListAllProgress() (map[int64]map[string]ProgressRecord, error) {
	rows, err := d.sql.Query(`SELECT series_id, chapter_url, page_index, completed, read_at FROM chapter_progress`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[int64]map[string]ProgressRecord)
	for rows.Next() {
		var r ProgressRecord
		var comp int
		if err := rows.Scan(&r.SeriesID, &r.ChapterURL, &r.PageIndex, &comp, &r.ReadAt); err != nil {
			return nil, err
		}
		r.Completed = comp == 1
		m := out[r.SeriesID]
		if m == nil {
			m = make(map[string]ProgressRecord)
			out[r.SeriesID] = m
		}
		m[r.ChapterURL] = r
	}
	return out, rows.Err()
}

// SaveRepo persists an extension repository URL.
func (d *DB) SaveRepo(r RepoRecord) error {
	_, err := d.sql.Exec(`
INSERT INTO repos (url, name, signing_key)
VALUES (?, ?, ?)
ON CONFLICT(url) DO UPDATE SET
	name = excluded.name,
	signing_key = excluded.signing_key`,
		r.URL, r.Name, r.SigningKey,
	)
	return err
}

// ListRepos returns all saved extension repositories.
func (d *DB) ListRepos() ([]RepoRecord, error) {
	rows, err := d.sql.Query(`SELECT url, name, signing_key FROM repos ORDER BY url ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []RepoRecord
	for rows.Next() {
		var r RepoRecord
		if err := rows.Scan(&r.URL, &r.Name, &r.SigningKey); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRepo removes a saved repository URL.
func (d *DB) DeleteRepo(url string) error {
	_, err := d.sql.Exec(`DELETE FROM repos WHERE url = ?`, url)
	return err
}

// DeleteExtension removes a registered extension package from the database.
func (d *DB) DeleteExtension(pkg string) error {
	_, err := d.sql.Exec(`DELETE FROM extensions WHERE package = ?`, pkg)
	return err
}

// GetSeries loads a single series by ID (also includes non-library entries opened from history).
func (d *DB) GetSeries(id int64) (SeriesRecord, error) {
	row := d.sql.QueryRow(`
SELECT s.id, s.source_id, s.url, s.title, s.in_library, s.body_json, s.chapters_json, s.updated_at,
       (SELECT COUNT(*) FROM chapter_progress p WHERE p.series_id = s.id AND p.completed = 1) AS read_count
FROM series s
WHERE s.id = ?`, id)
	var rec SeriesRecord
	var inLib, readCount int
	var bodyJSON, chaptersJSON string
	if err := row.Scan(&rec.ID, &rec.SourceID, &rec.URL, &rec.Title, &inLib, &bodyJSON, &chaptersJSON, &rec.UpdatedAt, &readCount); err != nil {
		return rec, err
	}
	rec.InLibrary = inLib == 1
	_ = json.Unmarshal([]byte(bodyJSON), &rec.Manga)
	_ = json.Unmarshal([]byte(chaptersJSON), &rec.Chapters)
	if unread := len(rec.Chapters) - readCount; unread > 0 {
		rec.UnreadCount = unread
	}
	return rec, nil
}

// SaveExtension persists an installed extension record.
func (d *DB) SaveExtension(ext ExtensionRecord) error {
	_, err := d.sql.Exec(`
INSERT INTO extensions (package, name, version, jar_path, signing_key)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(package) DO UPDATE SET
	name = excluded.name,
	version = excluded.version,
	jar_path = excluded.jar_path,
	signing_key = excluded.signing_key`,
		ext.Package, ext.Name, ext.Version, ext.JarPath, ext.SigningKey,
	)
	return err
}

// ListExtensions returns all registered local extension JARs.
func (d *DB) ListExtensions() ([]ExtensionRecord, error) {
	rows, err := d.sql.Query(`SELECT package, name, version, jar_path, signing_key FROM extensions ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ExtensionRecord
	for rows.Next() {
		var e ExtensionRecord
		if err := rows.Scan(&e.Package, &e.Name, &e.Version, &e.JarPath, &e.SigningKey); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) GetSetting(key, fallback string) string {
	var val string
	if err := d.sql.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val); err != nil {
		return fallback
	}
	return val
}

func (d *DB) SetSetting(key, value string) error {
	_, err := d.sql.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// Backup exports a consistent SQLite snapshot using VACUUM INTO and verifies it with PRAGMA quick_check.
func (d *DB) Backup(targetPath string) error {
	tmpPath := targetPath + ".new"
	_ = os.Remove(tmpPath)

	if _, err := d.sql.Exec(`VACUUM INTO ?`, tmpPath); err != nil {
		return fmt.Errorf("vacuum into: %w", err)
	}

	checkDB, err := sql.Open("sqlite", tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	var status string
	err = checkDB.QueryRow(`PRAGMA quick_check`).Scan(&status)
	_ = checkDB.Close()
	if err != nil || status != "ok" {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("backup quick_check failed: status=%q err=%v", status, err)
	}
	return os.Rename(tmpPath, targetPath)
}
