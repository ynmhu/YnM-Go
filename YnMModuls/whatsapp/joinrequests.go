// ╔══════════════════════════════════════════════════════════
// ║                      YnM-Go IRC Bot
// ║        Modern, többhálózatos IRC-bot Go nyelven
// ╠══════════════════════════════════════════════════════════
// ║  Szerzői jog © 2025–2026 Márkus (markus@ynm.hu)
// ║
// ║  🌐 https://ynm.hu        – YnM főoldal
// ║  🤖 https://ynm-go.ynm.hu – Bot oldala és dokumentáció
// ║  🐳 https://bot.ynm.hu    – Docker verzió panelje
// ║  🧪 https://demo.ynm.hu   – Online demo
// ║  📊 https://uptime.ynm.hu – Bot uptime rangsor
// ║  💬 https://forum.ynm.hu  – Hivatalos fórum
// ║  🗂️ https://git.ynm.hu/markus/YnM-Go – Forráskód
// ║
// ║  Az YnM-Go rendszert Márkus építette és irányítja,
// ║  AI-asszisztens segítségével. Ember áll a rendszer mögött.
// ║
// ║  Minden jog fenntartva. A kód Márkus tulajdona;
// ║  terjesztése vagy módosítása csak a szerző írásos
// ║  engedélyével engedélyezett.
// ╚══════════════════════════════════════════════════════════

package whatsapp

// WhatsApp group join-request screening.
//
// When a mapped group uses admin approval, the bot polls the pending
// requests (whatsmeow has no reliable "new request" event), sends the
// applicant ONE private trilingual (HU/RO/EN) question — where did you
// get the invite link, and why do you want to join? — stores the DM
// answer in a private SQLite DB (0600), notifies admins/owner by
// WhatsApp DM, and lets an admin/owner decide with:
//
//	!join list
//	!join approve <id>
//	!join reject <id>
//	!join status
//
// Privacy: applicant phone numbers, LIDs, group JIDs and answers are
// never logged and never relayed to IRC channels or WhatsApp groups.
// They are shown only in private replies to admin/owner users and in
// admin/owner WhatsApp DMs. The bot must be a WhatsApp group admin;
// without that it cannot list or decide requests and only logs the
// mapped IRC channel name once per state change.

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.ynm.hu/markus/YnM-Go/YnMIrC"

	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

const (
	joinStatusPendingSend = "pending_send"
	joinStatusWaiting     = "waiting"
	joinStatusAnswered    = "answered"
	joinStatusApproved    = "approved"
	joinStatusRejected    = "rejected"
	joinStatusExpired     = "expired"
	joinStatusClosed      = "closed_external"
)

const joinUsage = "Használat (csak admin/owner, privát válasz): !join list | !join approve <id> | !join reject <id> | !join status"

// joinWhatsAppClient is the small whatsmeow surface join screening
// needs; faked in tests.
type joinWhatsAppClient interface {
	IsConnected() bool
	GetGroupInfo(ctx context.Context, jid types.JID) (*types.GroupInfo, error)
	GetGroupRequestParticipants(ctx context.Context, jid types.JID) ([]types.GroupParticipantRequest, error)
	UpdateGroupRequestParticipants(ctx context.Context, jid types.JID, participantChanges []types.JID, action whatsmeow.ParticipantRequestChange) ([]types.GroupParticipant, error)
	SendMessage(ctx context.Context, to types.JID, message *waProto.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
	OwnJIDs() []types.JID
	AltJID(ctx context.Context, jid types.JID) (types.JID, error)
}

type joinClientAdapter struct{ *whatsmeow.Client }

func (a joinClientAdapter) OwnJIDs() []types.JID {
	if a.Client == nil || a.Store == nil {
		return nil
	}
	var out []types.JID
	if a.Store.ID != nil && !a.Store.ID.IsEmpty() {
		out = append(out, a.Store.ID.ToNonAD())
	}
	if !a.Store.LID.IsEmpty() {
		out = append(out, a.Store.LID.ToNonAD())
	}
	return out
}

func (a joinClientAdapter) AltJID(ctx context.Context, jid types.JID) (types.JID, error) {
	if a.Client == nil || a.Store == nil {
		return types.JID{}, fmt.Errorf("whatsapp client unavailable")
	}
	return a.Store.GetAltJID(ctx, jid.ToNonAD())
}

func (p *Plugin) joinClientOrNil() joinWhatsAppClient {
	if p.joinClient != nil {
		return p.joinClient
	}
	if p.waClient != nil {
		return joinClientAdapter{p.waClient}
	}
	return nil
}

// --- Private store ---

type joinRequest struct {
	ID             int64
	GroupJID       string
	Channel        string
	GroupName      string
	ApplicantJID   string
	ApplicantPhone string
	ApplicantLID   string
	PushName       string
	RequestedAt    time.Time
	QuestionSentAt time.Time
	AnsweredAt     time.Time
	Answer         string
	Status         string
	Attempts       int
	LastAttemptAt  time.Time
	DecidedBy      string
	DecidedAt      time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type joinStore struct{ db *sql.DB }

func openJoinStore(path string) (*joinStore, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return nil, fmt.Errorf("open join request store: %w", err)
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS join_requests (
		id               INTEGER PRIMARY KEY AUTOINCREMENT,
		group_jid        TEXT NOT NULL,
		channel          TEXT NOT NULL,
		group_name       TEXT NOT NULL DEFAULT '',
		applicant_jid    TEXT NOT NULL,
		applicant_phone  TEXT NOT NULL DEFAULT '',
		applicant_lid    TEXT NOT NULL DEFAULT '',
		push_name        TEXT NOT NULL DEFAULT '',
		requested_at     INTEGER NOT NULL,
		question_sent_at INTEGER NOT NULL DEFAULT 0,
		answered_at      INTEGER NOT NULL DEFAULT 0,
		answer           TEXT NOT NULL DEFAULT '',
		status           TEXT NOT NULL,
		attempts         INTEGER NOT NULL DEFAULT 0,
		last_attempt_at  INTEGER NOT NULL DEFAULT 0,
		decided_by       TEXT NOT NULL DEFAULT '',
		decided_at       INTEGER NOT NULL DEFAULT 0,
		created_at       INTEGER NOT NULL,
		updated_at       INTEGER NOT NULL,
		UNIQUE(group_jid, applicant_jid, requested_at)
	);
	CREATE INDEX IF NOT EXISTS idx_join_status ON join_requests(status, id);
	CREATE INDEX IF NOT EXISTS idx_join_phone ON join_requests(applicant_phone, status);
	CREATE INDEX IF NOT EXISTS idx_join_lid ON join_requests(applicant_lid, status);
	CREATE INDEX IF NOT EXISTS idx_join_group ON join_requests(group_jid, status);`)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("create join_requests table: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return &joinStore{db: db}, nil
}

func (s *joinStore) close() {
	if s != nil && s.db != nil {
		s.db.Close()
	}
}

const joinColumns = `id, group_jid, channel, group_name, applicant_jid,
	applicant_phone, applicant_lid, push_name, requested_at,
	question_sent_at, answered_at, answer, status, attempts,
	last_attempt_at, decided_by, decided_at, created_at, updated_at`

func scanJoinRequest(row interface{ Scan(...interface{}) error }) (*joinRequest, error) {
	var r joinRequest
	var requested, question, answered, lastAttempt, decided, created, updated int64
	err := row.Scan(&r.ID, &r.GroupJID, &r.Channel, &r.GroupName, &r.ApplicantJID,
		&r.ApplicantPhone, &r.ApplicantLID, &r.PushName, &requested,
		&question, &answered, &r.Answer, &r.Status, &r.Attempts,
		&lastAttempt, &r.DecidedBy, &decided, &created, &updated)
	if err != nil {
		return nil, err
	}
	r.RequestedAt = unixOrZero(requested)
	r.QuestionSentAt = unixOrZero(question)
	r.AnsweredAt = unixOrZero(answered)
	r.LastAttemptAt = unixOrZero(lastAttempt)
	r.DecidedAt = unixOrZero(decided)
	r.CreatedAt = unixOrZero(created)
	r.UpdatedAt = unixOrZero(updated)
	return &r, nil
}

func unixOrZero(v int64) time.Time {
	if v <= 0 {
		return time.Time{}
	}
	return time.Unix(v, 0)
}

func unixOrZeroValue(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// upsert inserts a newly seen pending request or returns the existing
// row for the same group+applicant+request time. created reports a
// brand-new row (the question has not been sent yet).
func (s *joinStore) upsert(r *joinRequest) (stored *joinRequest, created bool, err error) {
	now := time.Now()
	res, err := s.db.Exec(`INSERT OR IGNORE INTO join_requests
		(group_jid, channel, group_name, applicant_jid, applicant_phone,
		 applicant_lid, push_name, requested_at, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.GroupJID, r.Channel, r.GroupName, r.ApplicantJID, r.ApplicantPhone,
		r.ApplicantLID, r.PushName, r.RequestedAt.Unix(), joinStatusPendingSend,
		now.Unix(), now.Unix())
	if err != nil {
		return nil, false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		created = true
	}
	stored, err = s.byGroupApplicant(r.GroupJID, r.ApplicantJID, r.RequestedAt)
	if err != nil {
		return nil, false, err
	}
	// Fill in phone/LID/group name learned later without touching state.
	if (stored.ApplicantPhone == "" && r.ApplicantPhone != "") ||
		(stored.ApplicantLID == "" && r.ApplicantLID != "") ||
		(stored.GroupName == "" && r.GroupName != "") {
		_, _ = s.db.Exec(`UPDATE join_requests SET
			applicant_phone = CASE WHEN applicant_phone='' THEN ? ELSE applicant_phone END,
			applicant_lid = CASE WHEN applicant_lid='' THEN ? ELSE applicant_lid END,
			group_name = CASE WHEN group_name='' THEN ? ELSE group_name END,
			updated_at = ? WHERE id = ?`,
			r.ApplicantPhone, r.ApplicantLID, r.GroupName, now.Unix(), stored.ID)
		if stored.ApplicantPhone == "" {
			stored.ApplicantPhone = r.ApplicantPhone
		}
		if stored.ApplicantLID == "" {
			stored.ApplicantLID = r.ApplicantLID
		}
		if stored.GroupName == "" {
			stored.GroupName = r.GroupName
		}
	}
	return stored, created, nil
}

func (s *joinStore) byGroupApplicant(groupJID, applicantJID string, requestedAt time.Time) (*joinRequest, error) {
	return scanJoinRequest(s.db.QueryRow(
		`SELECT `+joinColumns+` FROM join_requests
		 WHERE group_jid = ? AND applicant_jid = ? AND requested_at = ?`,
		groupJID, applicantJID, requestedAt.Unix()))
}

func (s *joinStore) byID(id int64) (*joinRequest, error) {
	r, err := scanJoinRequest(s.db.QueryRow(
		`SELECT `+joinColumns+` FROM join_requests WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return r, err
}

func (s *joinStore) markQuestionSent(id int64, at time.Time) error {
	_, err := s.db.Exec(`UPDATE join_requests SET status = ?, question_sent_at = ?,
		attempts = attempts + 1, last_attempt_at = ?, updated_at = ? WHERE id = ?`,
		joinStatusWaiting, at.Unix(), at.Unix(), at.Unix(), id)
	return err
}

func (s *joinStore) markQuestionAttempt(id int64, at time.Time) error {
	_, err := s.db.Exec(`UPDATE join_requests SET attempts = attempts + 1,
		last_attempt_at = ?, updated_at = ? WHERE id = ?`, at.Unix(), at.Unix(), id)
	return err
}

func (s *joinStore) markAnswered(id int64, answer, pushName string, at time.Time) error {
	_, err := s.db.Exec(`UPDATE join_requests SET status = ?, answer = ?,
		answered_at = ?, push_name = CASE WHEN ? <> '' THEN ? ELSE push_name END,
		updated_at = ? WHERE id = ? AND status IN (?, ?)`,
		joinStatusAnswered, answer, at.Unix(), pushName, pushName, at.Unix(), id,
		joinStatusWaiting, joinStatusExpired)
	return err
}

func (s *joinStore) markDecided(id int64, status, decidedBy string, at time.Time) error {
	_, err := s.db.Exec(`UPDATE join_requests SET status = ?, decided_by = ?,
		decided_at = ?, updated_at = ? WHERE id = ?`,
		status, decidedBy, at.Unix(), at.Unix(), id)
	return err
}

// expireWaiting marks unanswered questions older than the expiry as
// expired. No reminder is sent and the request is not auto-rejected:
// an admin can still decide it, and a late DM answer is still accepted.
func (s *joinStore) expireWaiting(expiry time.Duration, now time.Time) (int64, error) {
	cutoff := now.Add(-expiry).Unix()
	res, err := s.db.Exec(`UPDATE join_requests SET status = ?, updated_at = ?
		WHERE status = ? AND question_sent_at > 0 AND question_sent_at < ?`,
		joinStatusExpired, now.Unix(), joinStatusWaiting, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// closeMissing marks active rows for a group that WhatsApp no longer
// lists as pending (approved/rejected elsewhere, or withdrawn).
func (s *joinStore) closeMissing(groupJID string, present map[string]bool, now time.Time) error {
	rows, err := s.db.Query(`SELECT id, applicant_jid, requested_at FROM join_requests
		WHERE group_jid = ? AND status IN (?, ?, ?, ?)`,
		groupJID, joinStatusPendingSend, joinStatusWaiting, joinStatusAnswered, joinStatusExpired)
	if err != nil {
		return err
	}
	type key struct {
		id  int64
		key string
	}
	var stale []int64
	for rows.Next() {
		var id, requested int64
		var applicant string
		if err := rows.Scan(&id, &applicant, &requested); err != nil {
			rows.Close()
			return err
		}
		if !present[applicant+"|"+strconv.FormatInt(requested, 10)] {
			stale = append(stale, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range stale {
		if _, err := s.db.Exec(`UPDATE join_requests SET status = ?, updated_at = ? WHERE id = ?`,
			joinStatusClosed, now.Unix(), id); err != nil {
			return err
		}
	}
	return nil
}

// waitingForApplicant finds the oldest unanswered request matching any
// of the sender's identifiers (exact JID, phone, or LID).
func (s *joinStore) waitingForApplicant(jids []string, phone string) (*joinRequest, error) {
	rows, err := s.db.Query(`SELECT `+joinColumns+` FROM join_requests
		WHERE status IN (?, ?) ORDER BY id ASC LIMIT 100`,
		joinStatusWaiting, joinStatusExpired)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jidSet := map[string]bool{}
	for _, j := range jids {
		if j != "" {
			jidSet[j] = true
		}
	}
	for rows.Next() {
		r, err := scanJoinRequest(rows)
		if err != nil {
			return nil, err
		}
		if jidSet[r.ApplicantJID] || (r.ApplicantLID != "" && jidSet[r.ApplicantLID]) ||
			(phone != "" && r.ApplicantPhone == phone) {
			return r, nil
		}
	}
	return nil, rows.Err()
}

func (s *joinStore) list(channel string, activeOnly bool, limit int) ([]*joinRequest, error) {
	query := `SELECT ` + joinColumns + ` FROM join_requests WHERE 1=1`
	var args []interface{}
	if channel != "" {
		query += ` AND channel = ? COLLATE NOCASE`
		args = append(args, channel)
	}
	if activeOnly {
		query += ` AND status IN (?, ?, ?, ?)`
		args = append(args, joinStatusPendingSend, joinStatusWaiting, joinStatusAnswered, joinStatusExpired)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*joinRequest
	for rows.Next() {
		r, err := scanJoinRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *joinStore) counts(channel string) (map[string]int, error) {
	query := `SELECT status, COUNT(*) FROM join_requests`
	var args []interface{}
	if channel != "" {
		query += ` WHERE channel = ? COLLATE NOCASE`
		args = append(args, channel)
	}
	query += ` GROUP BY status`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

// cleanup deletes decided/closed/expired rows after 30 days so phone
// numbers and answers are not kept forever.
func (s *joinStore) cleanup(now time.Time) {
	cutoff := now.Add(-30 * 24 * time.Hour).Unix()
	_, _ = s.db.Exec(`DELETE FROM join_requests
		WHERE status IN (?, ?, ?, ?) AND updated_at < ?`,
		joinStatusApproved, joinStatusRejected, joinStatusClosed, joinStatusExpired, cutoff)
}

// --- Polling ---

func (p *Plugin) joinRequestLoop() {
	if !p.cfg.joinRequestsEnabled() {
		return
	}
	// First check shortly after start (WhatsApp may still connect),
	// then on the configured interval.
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-p.stopped:
			return
		case <-timer.C:
		}
		p.pollJoinRequestsOnce()
		timer.Reset(p.cfg.joinPollInterval())
	}
}

func (p *Plugin) pollJoinRequestsOnce() {
	if !p.cfg.joinRequestsEnabled() || p.joinStore == nil {
		return
	}
	client := p.joinClientOrNil()
	if client == nil || !client.IsConnected() {
		return
	}
	now := time.Now()
	if _, err := p.joinStore.expireWaiting(p.cfg.joinExpiry(), now); err != nil {
		log.Printf("WhatsApp join requests: expiry update failed")
	}
	p.joinStore.cleanup(now)

	type group struct{ jid, channel string }
	groups := make([]group, 0, len(p.cfg.GroupChannels))
	for jid, channel := range p.cfg.GroupChannels {
		groups = append(groups, group{jid, channel})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].channel < groups[j].channel })

	for _, g := range groups {
		p.pollJoinGroup(client, g.jid, g.channel, now)
	}
}

func (p *Plugin) pollJoinGroup(client joinWhatsAppClient, groupJIDStr, channel string, now time.Time) {
	groupJID, err := types.ParseJID(groupJIDStr)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, 20*time.Second)
	defer cancel()
	info, err := client.GetGroupInfo(ctx, groupJID)
	if err != nil || info == nil {
		p.setJoinGroupAdmin(channel, false, false)
		log.Printf("WhatsApp join requests: group info unavailable for %s", channel)
		return
	}
	groupName := sanitizeGroupName(info.Name)
	if !botIsGroupAdmin(info, client.OwnJIDs()) {
		p.setJoinGroupAdmin(channel, false, true)
		return
	}
	p.setJoinGroupAdmin(channel, true, true)

	pending, err := client.GetGroupRequestParticipants(ctx, groupJID)
	if err != nil {
		log.Printf("WhatsApp join requests: pending list unavailable for %s", channel)
		return
	}
	present := map[string]bool{}
	for _, req := range pending {
		applicant := req.JID.ToNonAD()
		requestedAt := req.RequestedAt
		if requestedAt.IsZero() {
			requestedAt = now
		}
		present[applicant.String()+"|"+strconv.FormatInt(requestedAt.Unix(), 10)] = true

		phone, lid := "", ""
		switch applicant.Server {
		case types.DefaultUserServer:
			phone = applicant.User
		case types.HiddenUserServer:
			lid = applicant.String()
		}
		if alt, err := client.AltJID(ctx, applicant); err == nil && !alt.IsEmpty() {
			alt = alt.ToNonAD()
			if alt.Server == types.DefaultUserServer && phone == "" {
				phone = alt.User
			}
			if alt.Server == types.HiddenUserServer && lid == "" {
				lid = alt.String()
			}
		}

		stored, _, err := p.joinStore.upsert(&joinRequest{
			GroupJID: groupJID.String(), Channel: channel, GroupName: groupName,
			ApplicantJID: applicant.String(), ApplicantPhone: phone,
			ApplicantLID: lid, RequestedAt: requestedAt,
		})
		if err != nil {
			log.Printf("WhatsApp join requests: store failed for %s", channel)
			continue
		}
		if stored.Status == joinStatusPendingSend {
			p.sendJoinQuestion(client, stored, now)
		}
	}
	if err := p.joinStore.closeMissing(groupJID.String(), present, now); err != nil {
		log.Printf("WhatsApp join requests: stale cleanup failed for %s", channel)
	}
}

func botIsGroupAdmin(info *types.GroupInfo, own []types.JID) bool {
	ownSet := map[string]bool{}
	for _, jid := range own {
		if !jid.IsEmpty() {
			ownSet[jid.ToNonAD().String()] = true
		}
	}
	if len(ownSet) == 0 {
		return false
	}
	for _, participant := range info.Participants {
		if !participant.IsAdmin && !participant.IsSuperAdmin {
			continue
		}
		for _, candidate := range []types.JID{participant.JID, participant.PhoneNumber, participant.LID} {
			if !candidate.IsEmpty() && ownSet[candidate.ToNonAD().String()] {
				return true
			}
		}
	}
	return false
}

// setJoinGroupAdmin records bot-admin state per mapped channel and
// logs transitions only (channel name only, never JIDs/numbers).
func (p *Plugin) setJoinGroupAdmin(channel string, isAdmin, known bool) {
	p.joinAdminMutex.Lock()
	defer p.joinAdminMutex.Unlock()
	if p.joinGroupAdmin == nil {
		p.joinGroupAdmin = map[string]joinAdminState{}
	}
	prev, existed := p.joinGroupAdmin[channel]
	p.joinGroupAdmin[channel] = joinAdminState{isAdmin: isAdmin, known: known}
	if !known {
		return
	}
	if !existed || prev.known != known || prev.isAdmin != isAdmin {
		if isAdmin {
			log.Printf("WhatsApp join requests: bot is group admin for %s, screening active", channel)
		} else {
			log.Printf("⚠️ WhatsApp join requests: bot is NOT group admin for %s — make the bot number a group admin to screen join requests", channel)
		}
	}
}

type joinAdminState struct {
	isAdmin bool
	known   bool
}

func (p *Plugin) joinGroupAdminState(channel string) joinAdminState {
	p.joinAdminMutex.Lock()
	defer p.joinAdminMutex.Unlock()
	return p.joinGroupAdmin[channel]
}

// sendJoinQuestion sends the one trilingual question. Retries are
// capped (3 attempts) so an unreachable applicant is not spammed.
func (p *Plugin) sendJoinQuestion(client joinWhatsAppClient, req *joinRequest, now time.Time) {
	if req.Attempts >= 3 {
		return
	}
	if req.Attempts > 0 && now.Sub(req.LastAttemptAt) < 5*time.Minute {
		return
	}
	applicantJID, err := types.ParseJID(req.ApplicantJID)
	if err != nil {
		_ = p.joinStore.markQuestionAttempt(req.ID, now)
		return
	}
	if err := p.sendJoinDM(client, applicantJID, joinQuestionText(req.GroupName)); err != nil {
		_ = p.joinStore.markQuestionAttempt(req.ID, now)
		log.Printf("WhatsApp join requests: question send failed for %s (request #%d)", req.Channel, req.ID)
		return
	}
	if err := p.joinStore.markQuestionSent(req.ID, now); err != nil {
		log.Printf("WhatsApp join requests: question state save failed for %s", req.Channel)
		return
	}
	log.Printf("WhatsApp join requests: question sent for %s (request #%d)", req.Channel, req.ID)
}

func (p *Plugin) sendJoinDM(client joinWhatsAppClient, to types.JID, text string) error {
	ctx, cancel := context.WithTimeout(p.ctx, waSendTimeout)
	defer cancel()
	_, err := client.SendMessage(ctx, to.ToNonAD(), &waProto.Message{
		Conversation: proto.String(text),
	})
	return err
}

// --- Trilingual texts (HU/RO/EN) ---

func joinGroupDisplayName(name string) string {
	if strings.TrimSpace(name) == "" {
		return "YnM-Go"
	}
	return name
}

func joinQuestionText(groupName string) string {
	group := joinGroupDisplayName(groupName)
	return "Szia! Csatlakozási kérelmet adtál be a(z) „" + group + "” WhatsApp-csoportba. " +
		"Kérlek, válaszolj erre az üzenetre röviden: honnan kaptad a meghívólinket, és miért szeretnél csatlakozni? " +
		"A válaszodat csak a csoport adminjai/ownere látják.\n\n" +
		"Salut! Ai trimis o cerere de alăturare la grupul de WhatsApp „" + group + "”. " +
		"Te rugăm să răspunzi scurt la acest mesaj: de unde ai primit linkul de invitație și de ce vrei să te alături? " +
		"Răspunsul tău va fi văzut doar de administratorii/proprietarul grupului.\n\n" +
		"Hi! You requested to join the “" + group + "” WhatsApp group. " +
		"Please reply briefly to this message: where did you get the invite link, and why do you want to join? " +
		"Your answer will only be seen by the group admins/owner."
}

func joinAnswerAckText() string {
	return "Köszönjük a választ! Egy admin ellenőrzi, és dönt a csatlakozásról.\n" +
		"Mulțumim pentru răspuns! Un administrator îl va verifica și va decide asupra alăturării.\n" +
		"Thank you for your answer! An admin will review it and decide on your request."
}

func joinDecisionText(approved bool, groupName string) string {
	group := joinGroupDisplayName(groupName)
	if approved {
		return "Jóváhagytuk a csatlakozásodat a(z) „" + group + "” WhatsApp-csoportba. Üdv a csoportban!\n" +
			"Cererea ta de alăturare la grupul de WhatsApp „" + group + "” a fost aprobată. Bine ai venit în grup!\n" +
			"Your request to join the “" + group + "” WhatsApp group has been approved. Welcome to the group!"
	}
	return "Sajnáljuk, a(z) „" + group + "” WhatsApp-csoportba való csatlakozási kérelmedet nem hagytuk jóvá.\n" +
		"Ne pare rău, cererea ta de alăturare la grupul de WhatsApp „" + group + "” nu a fost aprobată.\n" +
		"Sorry, your request to join the “" + group + "” WhatsApp group was not approved."
}

// --- DM answers ---

// handleJoinAnswerDM records a private reply from an applicant.
// Returns true when the DM was a join answer (handled, do not relay
// or dispatch it anywhere else).
func (p *Plugin) handleJoinAnswerDM(senderJIDs []string, senderPhone, pushName, text string) bool {
	if p.joinStore == nil || !p.cfg.joinRequestsEnabled() {
		return false
	}
	answer := strings.TrimSpace(text)
	if answer == "" {
		return false
	}
	req, err := p.joinStore.waitingForApplicant(senderJIDs, senderPhone)
	if err != nil || req == nil {
		return false
	}
	if runes := []rune(answer); len(runes) > 1000 {
		answer = strings.TrimSpace(string(runes[:1000]))
	}
	now := time.Now()
	if err := p.joinStore.markAnswered(req.ID, answer, sanitizeGroupName(pushName), now); err != nil {
		log.Printf("WhatsApp join requests: answer save failed for %s", req.Channel)
		return true
	}
	req.Status = joinStatusAnswered
	req.Answer = answer
	req.AnsweredAt = now
	if pushName != "" {
		req.PushName = sanitizeGroupName(pushName)
	}
	log.Printf("WhatsApp join requests: answer received for %s (request #%d)", req.Channel, req.ID)

	client := p.joinClientOrNil()
	if client != nil && client.IsConnected() {
		if applicantJID, err := types.ParseJID(req.ApplicantJID); err == nil {
			_ = p.sendJoinDM(client, applicantJID, joinAnswerAckText())
		}
	}
	p.notifyJoinAdmins(req)
	return true
}

// notifyJoinAdmins sends the answered request to admin/owner WhatsApp
// numbers only. The phone/answer never go to a group or IRC channel.
func (p *Plugin) notifyJoinAdmins(req *joinRequest) {
	client := p.joinClientOrNil()
	if client == nil || !client.IsConnected() {
		return
	}
	recipients := p.joinAdminPhones(req)
	if len(recipients) == 0 {
		log.Printf("WhatsApp join requests: no admin WhatsApp number configured to notify for %s", req.Channel)
		return
	}
	text := "📥 Új WhatsApp csatlakozási kérelem\n" + formatJoinRequest(req) +
		"\nJóváhagyás: !join approve " + strconv.FormatInt(req.ID, 10) +
		"\nElutasítás: !join reject " + strconv.FormatInt(req.ID, 10)
	for _, phone := range recipients {
		_ = p.sendJoinDM(client, types.NewJID(phone, types.DefaultUserServer), text)
	}
}

// NotifyOwner sends a private WhatsApp message to the owner
// numbers only (support !help alert, Márkus 2026-12-31). The text
// never goes to a group. Returns how many recipients got it.
func (p *Plugin) NotifyOwner(text string) int {
	client := p.joinClientOrNil()
	if client == nil || !client.IsConnected() {
		return 0
	}
	seen := map[string]bool{}
	n := 0
	send := func(phone string) {
		phone = extractPhoneNumber(phone)
		if phone == "" || seen[phone] {
			return
		}
		seen[phone] = true
		if err := p.sendJoinDM(client, types.NewJID(phone, types.DefaultUserServer), text); err == nil {
			n++
		}
	}
	if p.dispatcher != nil {
		for phone, id := range p.cfg.Identities {
			if strings.EqualFold(p.dispatcher.UserRole(id.Nick, id.Hostmask, ""), "owner") {
				send(phone)
			}
		}
	}
	if n == 0 {
		// No mapped owner identity: fall back to the private
		// config admin list so the alert still arrives.
		for _, admin := range p.cfg.Admins.WhatsApp {
			send(admin)
		}
	}
	return n
}

// joinAdminPhones collects admin/owner WhatsApp numbers: the private
// config admin list plus mapped identities whose bot role is
// admin/owner. The applicant is excluded.
func (p *Plugin) joinAdminPhones(req *joinRequest) []string {
	seen := map[string]bool{}
	var out []string
	add := func(phone string) {
		phone = extractPhoneNumber(phone)
		if phone == "" || seen[phone] || phone == req.ApplicantPhone {
			return
		}
		seen[phone] = true
		out = append(out, phone)
	}
	for _, admin := range p.cfg.Admins.WhatsApp {
		add(admin)
	}
	if p.dispatcher != nil {
		for phone, id := range p.cfg.Identities {
			role := strings.ToLower(p.dispatcher.UserRole(id.Nick, id.Hostmask, req.Channel))
			if role == "admin" || role == "owner" {
				add(phone)
			}
		}
	}
	sort.Strings(out)
	return out
}

func formatJoinRequest(req *joinRequest) string {
	who := req.PushName
	if who == "" {
		who = "Jelentkező"
	}
	phone := "telefonszám nem látható (LID)"
	if req.ApplicantPhone != "" {
		phone = "+" + req.ApplicantPhone
	}
	lines := []string{
		fmt.Sprintf("#%d | %s | %s | %s | állapot: %s",
			req.ID, joinGroupDisplayName(req.GroupName), who, phone, joinStatusLabel(req.Status)),
	}
	if !req.RequestedAt.IsZero() {
		lines = append(lines, "Kérelem: "+req.RequestedAt.Format("2006-01-02 15:04"))
	}
	if req.Answer != "" {
		lines = append(lines, "Válasz: "+req.Answer)
	} else if req.Status == joinStatusWaiting || req.Status == joinStatusPendingSend {
		lines = append(lines, "Válasz: még nincs")
	}
	return strings.Join(lines, "\n")
}

func joinStatusLabel(status string) string {
	switch status {
	case joinStatusPendingSend:
		return "kérdés küldése folyamatban"
	case joinStatusWaiting:
		return "válaszra vár"
	case joinStatusAnswered:
		return "válaszolt, döntésre vár"
	case joinStatusApproved:
		return "jóváhagyva"
	case joinStatusRejected:
		return "elutasítva"
	case joinStatusExpired:
		return "lejárt (válasz nélkül)"
	case joinStatusClosed:
		return "lezárva (máshol eldöntve/visszavonva)"
	default:
		return status
	}
}

// --- !join command (admin/owner, private reply) ---

func isJoinCommandText(text string) bool {
	return commandName(text) == "join" && isCommandText(text)
}

// joinCommandScope reports whether the caller may use !join and, for
// a channel-scoped admin, which mapped channel they may manage.
// Owner and config admins may manage every group; a bot admin may
// manage the mapped group of the channel they asked from.
func (p *Plugin) joinCommandScope(msg YnMIrC.Message) (scopeChannel string, allowed bool) {
	if msg.Source == "whatsapp" && p.isWhatsAppAdmin(msg.SourceID) {
		return "", true
	}
	if msg.Source != "whatsapp" && p.isIRCAdmin(msg) {
		return "", true
	}
	if p.dispatcher == nil {
		return "", false
	}
	hostmask := msg.Hostmask
	if hostmask == "" {
		hostmask = msg.Sender
	}
	role := strings.ToLower(p.dispatcher.UserRole(msg.Nick, hostmask, msg.Channel))
	switch role {
	case "owner":
		return "", true
	case "admin":
		if p.cfg.isMappedChannel(msg.Channel) {
			return msg.Channel, true
		}
	}
	return "", false
}

func (p *Plugin) handleJoinCommand(msg YnMIrC.Message) (reply string, handled bool) {
	if !isJoinCommandText(msg.Text) {
		return "", false
	}
	if !p.cfg.joinRequestsEnabled() {
		return "⛔ !join: a csatlakozás-szűrés ki van kapcsolva a WhatsApp configban.", true
	}
	if p.joinStore == nil {
		return "⛔ !join: a csatlakozási tár nem elérhető.", true
	}
	scope, allowed := p.joinCommandScope(msg)
	if !allowed {
		return "⛔ !join: csak admin/owner használhatja (admin a saját leképezett szobájából).", true
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) < 2 {
		return joinUsage, true
	}
	switch strings.ToLower(fields[1]) {
	case "list", "lista":
		return p.joinListReply(scope), true
	case "status", "allapot", "állapot":
		return p.joinStatusReply(scope), true
	case "approve", "accept", "elfogad", "jovahagy", "jóváhagy":
		if len(fields) != 3 {
			return "Használat: !join approve <id>", true
		}
		return p.joinDecide(fields[2], true, scope, msg.Nick), true
	case "reject", "deny", "elutasit", "elutasít":
		if len(fields) != 3 {
			return "Használat: !join reject <id>", true
		}
		return p.joinDecide(fields[2], false, scope, msg.Nick), true
	default:
		return joinUsage, true
	}
}

func (p *Plugin) joinListReply(scope string) string {
	requests, err := p.joinStore.list(scope, true, 20)
	if err != nil {
		return "⛔ !join list: adatbázis hiba."
	}
	if len(requests) == 0 {
		return "📥 Nincs függő WhatsApp csatlakozási kérelem."
	}
	lines := []string{fmt.Sprintf("📥 Függő WhatsApp csatlakozási kérelmek (%d):", len(requests))}
	for _, req := range requests {
		lines = append(lines, formatJoinRequest(req))
	}
	lines = append(lines, "Döntés: !join approve <id> | !join reject <id>")
	return strings.Join(lines, "\n")
}

func (p *Plugin) joinStatusReply(scope string) string {
	channels := []string{}
	if scope != "" {
		channels = append(channels, scope)
	} else {
		seen := map[string]bool{}
		for _, channel := range p.cfg.GroupChannels {
			if !seen[strings.ToLower(channel)] {
				seen[strings.ToLower(channel)] = true
				channels = append(channels, channel)
			}
		}
		sort.Strings(channels)
	}
	lines := []string{"📥 WhatsApp csatlakozás-szűrés állapota:"}
	for _, channel := range channels {
		state := p.joinGroupAdminState(channel)
		adminText := "bot csoportadmin: még nem ellenőrizve"
		if state.known && state.isAdmin {
			adminText = "bot csoportadmin: igen ✅"
		} else if state.known {
			adminText = "bot csoportadmin: NEM ❌ (a bot számát csoportadminná kell tenni)"
		}
		counts, _ := p.joinStore.counts(channel)
		lines = append(lines, fmt.Sprintf("%s | %s | válaszra vár: %d | döntésre vár: %d | lejárt: %d",
			channel, adminText, counts[joinStatusWaiting]+counts[joinStatusPendingSend],
			counts[joinStatusAnswered], counts[joinStatusExpired]))
	}
	return strings.Join(lines, "\n")
}

func (p *Plugin) joinDecide(idText string, approve bool, scope, decidedBy string) string {
	id, err := strconv.ParseInt(strings.TrimSpace(idText), 10, 64)
	if err != nil || id <= 0 {
		return "⛔ !join: érvénytelen id. " + joinUsage
	}
	req, err := p.joinStore.byID(id)
	if err != nil {
		return "⛔ !join: adatbázis hiba."
	}
	if req == nil {
		return fmt.Sprintf("⛔ !join: nincs #%d csatlakozási kérelem.", id)
	}
	if scope != "" && !strings.EqualFold(req.Channel, scope) {
		return "⛔ !join: ez a kérelem másik csoporthoz tartozik."
	}
	switch req.Status {
	case joinStatusPendingSend, joinStatusWaiting, joinStatusAnswered, joinStatusExpired:
	default:
		return fmt.Sprintf("⛔ !join: a #%d kérelem már lezárult (%s).", id, joinStatusLabel(req.Status))
	}
	client := p.joinClientOrNil()
	if client == nil || !client.IsConnected() {
		return "⛔ !join: a WhatsApp kapcsolat nem él, próbáld újra később."
	}
	groupJID, err := types.ParseJID(req.GroupJID)
	if err != nil {
		return "⛔ !join: hibás csoportazonosító a tárban."
	}
	applicantJID, err := types.ParseJID(req.ApplicantJID)
	if err != nil {
		return "⛔ !join: hibás jelentkező-azonosító a tárban."
	}
	action := whatsmeow.ParticipantChangeReject
	newStatus := joinStatusRejected
	if approve {
		action = whatsmeow.ParticipantChangeApprove
		newStatus = joinStatusApproved
	}
	ctx, cancel := context.WithTimeout(p.ctx, 20*time.Second)
	defer cancel()
	results, err := client.UpdateGroupRequestParticipants(ctx, groupJID, []types.JID{applicantJID.ToNonAD()}, action)
	if err != nil {
		log.Printf("WhatsApp join requests: decision failed for %s (request #%d)", req.Channel, req.ID)
		return "⛔ !join: a WhatsApp döntés nem sikerült (bot csoportadmin jog kell). Próbáld újra."
	}
	for _, result := range results {
		if result.Error != 0 {
			log.Printf("WhatsApp join requests: decision error %d for %s (request #%d)", result.Error, req.Channel, req.ID)
			return fmt.Sprintf("⛔ !join: a WhatsApp elutasította a döntést (hibakód %d).", result.Error)
		}
	}
	now := time.Now()
	if err := p.joinStore.markDecided(req.ID, newStatus, decidedBy, now); err != nil {
		return "⚠️ !join: a döntés WhatsAppon megtörtént, de a helyi állapot mentése hibázott."
	}
	req.Status = newStatus
	// Tell the applicant (trilingual) and the other admins (no phone).
	_ = p.sendJoinDM(client, applicantJID, joinDecisionText(approve, req.GroupName))
	decisionWord := "elutasította"
	if approve {
		decisionWord = "jóváhagyta"
	}
	for _, phone := range p.joinAdminPhones(req) {
		_ = p.sendJoinDM(client, types.NewJID(phone, types.DefaultUserServer),
			fmt.Sprintf("📥 #%d WhatsApp csatlakozási kérelmet %s %s (%s).",
				req.ID, decidedBy, decisionWord, joinGroupDisplayName(req.GroupName)))
	}
	log.Printf("WhatsApp join requests: request #%d %s for %s", req.ID, newStatus, req.Channel)
	if approve {
		return fmt.Sprintf("✅ #%d csatlakozási kérelem jóváhagyva (%s).", req.ID, joinGroupDisplayName(req.GroupName))
	}
	return fmt.Sprintf("✅ #%d csatlakozási kérelem elutasítva (%s).", req.ID, joinGroupDisplayName(req.GroupName))
}
