package store

// library.go
const (
	sqlDownloadEntryInsertLibraryEntries = `INSERT INTO library_entries(repo,repository_id,added_at) VALUES(?,?,?)`
	sqlDownloadEntryUpdateLibraryEntries = `UPDATE library_entries SET repository_id=?,repo=?,restore_pending=0 WHERE id=?`
	sqlEntryByRepositoryID               = `SELECT id FROM library_entries WHERE repository_id=? AND repository_id>0`
	sqlHasEntrySelectLibraryEntries      = `SELECT EXISTS(SELECT 1 FROM active_library_entries WHERE id=?)`
	sqlMoveRepository                    = `UPDATE library_entries SET repo=?,restore_pending=0 WHERE id=? AND repository_id=? AND repository_id>0 AND repo=? AND removed_at=?`
	sqlIdentifySelectLibraryEntries      = `SELECT repository_id,restore_pending FROM active_library_entries WHERE id=?`
	sqlUnconfirmedHistory                = `SELECT EXISTS(
		SELECT 1 FROM library_entries p JOIN library_entries k ON k.id=?2
		WHERE p.id=?1 AND p.repository_id=0 AND p.repo=k.repo
		AND (k.removed_at=-9223372036854775808 OR p.added_at<=k.removed_at)
		AND EXISTS(SELECT 1 FROM download_history WHERE entry_id=p.id)
	)`

	// A removed repository still matters when a path is reused.
	sqlEntryFields = `SELECT e.id,e.repository_id,e.repo,e.tracking,e.pinned,e.category_id,e.added_at,
		EXISTS(SELECT 1 FROM library_entries other
		       WHERE other.repo=e.repo AND other.repository_id>0 AND other.id<>e.id),
		COALESCE(s.enabled,0),e.restore_pending`
	sqlEntryTables = ` FROM active_library_entries e
	LEFT JOIN release_subscriptions s ON s.entry_id=e.id AND s.repository_id=e.repository_id`
	sqlEntryOrder     = ` ORDER BY e.id`
	sqlLibraryEntries = sqlEntryFields + sqlEntryTables + sqlEntryOrder
	// Only Last() is needed by maintenance. Preserve the history tie break.
	sqlCheckEntries = sqlEntryFields + `,h.completed_at,h.catalog_origin` + sqlEntryTables + `
 LEFT JOIN download_history h ON h.task_id=(
 SELECT task_id FROM download_history WHERE entry_id=e.id
 ORDER BY completed_at DESC,task_id LIMIT 1)`
	sqlCheckPath     = ` WHERE e.repo=(SELECT repo FROM active_library_entries WHERE id=?)`
	sqlHistoryFields = `h.task_id,h.path,h.tag,h.source,h.asset_id,h.release_id,
		h.size,h.completed_at,h.verified,h.updated_at,h.sha256,h.digest_source,h.final_sha256,h.prerelease,h.catalog_origin,h.expected_sha256,h.original_name,h.original_url,h.content_uri,h.display_name,h.target_os,h.target_arch,h.target_variant`
	sqlLibraryHistory = `SELECT e.id,` + sqlHistoryFields + `
	FROM active_library_entries e JOIN download_history h ON h.entry_id=e.id
	ORDER BY e.id,h.completed_at DESC,h.task_id`
	sqlRemovedDownloads = `SELECT e.repository_id,e.repo,` + sqlHistoryFields + `
	FROM library_entries e JOIN download_history h ON h.entry_id=e.id
	WHERE e.removed_at<>? AND e.repository_id>0 AND e.restore_pending=0
	AND e.repository_id IN (SELECT value FROM json_each(?))
	ORDER BY e.id,h.completed_at DESC,h.task_id`
	sqlLibraryPaths         = `SELECT h.path FROM active_library_entries e JOIN download_history h ON h.entry_id=e.id WHERE h.content_uri=''`
	sqlRepositoryIdentities = `SELECT repository_id,repo FROM active_library_entries ORDER BY id`
	sqlKnownRepository      = `SELECT EXISTS(
		SELECT 1 FROM active_library_entries WHERE repository_id=? AND repository_id>0 AND repo=?
	)`
	sqlKnownPath = `SELECT EXISTS(
		SELECT 1 FROM active_library_entries e WHERE e.repo=? AND e.repository_id>0 AND e.restore_pending=0
		AND NOT EXISTS(SELECT 1 FROM library_entries other
		               WHERE other.repo=e.repo AND other.repository_id>0 AND other.id<>e.id)
		AND NOT EXISTS(SELECT 1 FROM refresh_state f
		               WHERE f.entry_id=e.id AND f.kind='repository' AND f.last_error='identity_changed')
	)`

	sqlAddRepository = `UPDATE library_entries SET repo=?,category_id=?,restore_pending=0,
		added_at=CASE WHEN removed_at=-9223372036854775808 THEN added_at ELSE ? END,
		tracking=tracking OR removed_at<>-9223372036854775808,
		removed_at=-9223372036854775808
	WHERE id=?`
	sqlBindVerifiedPath = `INSERT INTO settings(key,value) SELECT ?,?
	WHERE EXISTS(SELECT 1 FROM settings WHERE key=?)
	   OR EXISTS(SELECT 1 FROM library_entries WHERE repo=? AND id<>? AND repository_id>0)
	ON CONFLICT(key) DO UPDATE SET value=excluded.value`
	sqlVacateMovedPath = `INSERT INTO settings(key,value) VALUES(?,?)
	ON CONFLICT(key) DO UPDATE SET value=excluded.value WHERE settings.value=?`
	sqlMergeEntryDeleteLibraryEntries = `DELETE FROM library_entries WHERE id=?`
	sqlMergeEntryInsertRefreshState   = `INSERT INTO refresh_state(
		entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error)
	SELECT ?,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error
	FROM refresh_state WHERE entry_id=?
	ON CONFLICT(entry_id,kind) DO UPDATE SET
		last_success_at=MAX(last_success_at,excluded.last_success_at),
		cooldown_until=MAX(cooldown_until,excluded.cooldown_until),
		next_due_at=CASE WHEN excluded.last_attempt_at>last_attempt_at THEN excluded.next_due_at ELSE next_due_at END,
		failure_count=CASE WHEN excluded.last_attempt_at>last_attempt_at THEN excluded.failure_count ELSE failure_count END,
		last_error=CASE WHEN excluded.last_attempt_at>last_attempt_at THEN excluded.last_error ELSE last_error END,
		last_attempt_at=MAX(last_attempt_at,excluded.last_attempt_at)`
	sqlMergeEntryUpdateDownloadHistory = `UPDATE download_history SET entry_id=? WHERE entry_id=?`
	// A restored path may resolve to an app already in the library. Keep its
	// local settings just as RestoreLibrary does for an immediate ID match.
	// Only a removed destination adopts the restored entry's settings.
	sqlMergeEntryUpdateLibraryEntries = `UPDATE library_entries AS dst SET
		added_at=CASE WHEN dst.removed_at<>-9223372036854775808 THEN src.added_at ELSE MIN(dst.added_at,src.added_at) END,
		pinned=CASE WHEN src.restore_pending THEN src.pinned ELSE dst.pinned OR src.pinned END,
		category_id=CASE WHEN dst.category_id=0 OR src.restore_pending THEN src.category_id ELSE dst.category_id END,
		tracking=(dst.tracking OR dst.removed_at<>-9223372036854775808) AND src.tracking,
		removed_at=CASE WHEN src.restore_pending OR EXISTS(SELECT 1 FROM download_history WHERE entry_id=src.id AND completed_at>dst.removed_at)
		                THEN -9223372036854775808 ELSE dst.removed_at END
	FROM library_entries AS src WHERE src.id=? AND dst.id=?
		AND (NOT src.restore_pending OR dst.removed_at<>-9223372036854775808)`
	sqlRecordDownloadInsertDownloadHistory = `INSERT INTO download_history(
		task_id,entry_id,completed_at,path,tag,release_id,asset_id,size,source,verified,
		updated_at,sha256,digest_source,final_sha256,prerelease,catalog_origin,expected_sha256,original_name,original_url,content_uri,display_name,target_os,target_arch,target_variant)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	sqlRecordDownloadSelectDownloadHistory = `SELECT EXISTS(SELECT 1 FROM download_history WHERE task_id=?)`
	sqlRecoverDownloadURL                  = `UPDATE download_history SET original_url=?
	WHERE task_id=? AND path=? AND completed_at=? AND size=? AND release_id=? AND tag=? AND final_sha256=?
	  AND asset_id=0 AND original_url='' AND content_uri='' AND path<>''`
	sqlRecordDownloadUpdateLibraryEntries = `UPDATE library_entries SET removed_at=-9223372036854775808,tracking=1,added_at=?
	WHERE id=? AND removed_at<>-9223372036854775808 AND removed_at<?`
	sqlRemoveEntryUpdateLibraryEntries = `UPDATE library_entries SET removed_at=?,tracking=0 WHERE id=? AND removed_at=-9223372036854775808`
	sqlRemovedEntryByName              = `SELECT id FROM library_entries
	WHERE repo=? AND (repository_id=0 OR restore_pending=0) AND removed_at<>-9223372036854775808 AND removed_at>=? ORDER BY removed_at LIMIT 1`
	sqlSetPinnedUpdateLibraryEntries   = `UPDATE library_entries SET pinned=? WHERE id=? AND removed_at=-9223372036854775808`
	sqlSetTrackingUpdateLibraryEntries = `UPDATE library_entries SET tracking=? WHERE id=? AND removed_at=-9223372036854775808`
	sqlUnambiguousEntryByName          = `SELECT MIN(id) FROM library_entries e WHERE repo=? AND NOT EXISTS (
		SELECT 1 FROM refresh_state f WHERE f.entry_id=e.id AND f.kind='repository' AND f.last_error='identity_changed'
	) HAVING COUNT(*)=1 AND MAX(restore_pending)=0 AND MAX(removed_at)=-9223372036854775808
	AND (?2=-9223372036854775808 OR MAX(added_at)<=?2)`
	sqlUnidentifiedEntryByName = `SELECT id FROM library_entries WHERE repo=? AND repository_id=0`
)

// refresh.go
const (
	sqlRefreshByEntryAndKind         = " WHERE entry_id=? AND kind=?"
	sqlSaveRefreshInsertRefreshState = `INSERT INTO refresh_state(entry_id,kind,next_due_at,last_attempt_at,last_success_at,cooldown_until,failure_count,last_error)
 VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(entry_id,kind) DO UPDATE SET next_due_at=excluded.next_due_at,last_attempt_at=excluded.last_attempt_at,
 last_success_at=excluded.last_success_at,cooldown_until=excluded.cooldown_until,failure_count=excluded.failure_count,last_error=excluded.last_error`
)

// schema.go
const (
	sqlConfigureConnection = `PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA synchronous=FULL;`
	sqlReadSchemaVersion   = "PRAGMA user_version"
	sqlSetSchemaVersion    = "PRAGMA user_version=%d"
)

// store.go
const (
	sqlForgetTask         = `DELETE FROM tasks WHERE id=?1 AND payload=?2 AND NOT EXISTS (SELECT 1 FROM download_history WHERE task_id=?1)`
	sqlClearCanceledTasks = `DELETE FROM tasks WHERE id IN (SELECT value FROM json_each(?))
		AND lower(json_extract(CAST(payload AS TEXT),'$.State'))=? RETURNING id`
	sqlClearIndexedTasksDeleteTasks = `DELETE FROM tasks WHERE id=?1 AND EXISTS (
		SELECT 1 FROM download_history h JOIN library_entries e ON e.id=h.entry_id
		WHERE h.task_id=?1 AND h.content_uri=?10
		  AND ((?10='' AND h.path=?2 AND h.path<>'') OR
		       (?10<>'' AND ?8<>'' AND ?9<>'' AND ?11<>'' AND h.display_name=?11 AND h.original_name=?8
		        AND h.original_url=?9 AND h.final_sha256=?7 AND h.completed_at=?6 AND h.size=?12
            AND h.target_os=?13 AND h.target_arch=?14 AND h.target_variant=?15))
		  AND (?3=0 OR e.repository_id IN (0,?3))
		  AND (?4=0 OR h.release_id IN (0,?4))
		  AND (?5=0 OR h.asset_id IN (0,?5))
		  AND (?6=-9223372036854775808 OR h.completed_at IN (-9223372036854775808,?6))
		  AND (?7='' OR h.final_sha256 IN ('',?7))
	)`
	sqlGetSelectSettings          = "SELECT value FROM settings WHERE key=?"
	sqlMappingBytesSelectSettings = "SELECT COALESCE((SELECT length(CAST(value AS BLOB)) FROM settings WHERE key='hosts'),0)"
	sqlPutInsertSettings          = "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value"
	sqlSaveTaskInsertTasks        = "INSERT INTO tasks(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload"
	sqlTasksSelectTasks           = "SELECT id,payload FROM tasks WHERE typeof(id)='text' ORDER BY rowid"
)
