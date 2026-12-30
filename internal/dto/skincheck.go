package dto

import (
	"encoding/json"
	"strings"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/pkg/usermsg"
)

// CreateSkinCheckResponse is returned after POST /api/v1/skin-checks succeeds.
// When AI runs synchronously, analysis.coach contains structured coach feedback (or error_message on pipeline failure).
type CreateSkinCheckResponse struct {
	Check     SkinCheckSummary    `json:"check"`
	Analysis  SkinAnalysisSummary `json:"analysis"`
	ImageURLs []string            `json:"image_urls"`
	// AnalysisPending is true when the photo (or skip-mode check) was saved but
	// the coach result is not available yet and will be filled in later. The
	// client should show a short maintenance note instead of an empty coach.
	//
	// It is set when the in-process AI health tracker is down, when
	// analysis.coach.error_message is domain.DeferredAnalysisMessage, or when
	// a failed row from the credit-balance window (created at or after
	// domain.AIAnalysisOutageSince) has an empty or generic error. A normal
	// in-flight job (status pending or processing while the tracker is healthy)
	// leaves it unset — clients keep polling GET /skin-checks/:id.
	// Distinct from analysis.status "pending".
	AnalysisPending bool `json:"analysis_pending,omitempty"`
	// Streak is set on create when the check-in updated the user's streak
	// (omitted on GET poll responses). Used so the client can toast auto-freeze.
	Streak *SkinCheckStreakMeta `json:"streak,omitempty"`
}

// SkinCheckStreakMeta summarizes streak side-effects of a successful check-in create.
//
// AutoFreezeApplied is true when the system spent one freeze to cover a single
// missed day (auto-freeze). Manual freezes are never applied here — those go
// through POST /me/streak/freeze.
type SkinCheckStreakMeta struct {
	AutoFreezeApplied   bool    `json:"auto_freeze_applied"`
	CatchUpContinued    bool    `json:"catch_up_continued,omitempty"`
	UnusedFreezeCleared bool    `json:"unused_freeze_cleared,omitempty"`
	CurrentStreak       int     `json:"current_streak"`
	FreezesAvailable    int     `json:"freezes_available"`
	ProtectedUntil      *string `json:"protected_until,omitempty"`
}

// SkinCheckSummary is a compact payload for API responses.
type SkinCheckSummary struct {
	ID              string            `json:"id"`
	UserID          string            `json:"user_id"`
	Title           string            `json:"title,omitempty"`
	UserNote        string            `json:"user_note,omitempty"`
	EnvironmentNote string            `json:"environment_note,omitempty"`
	Conditions      []string          `json:"conditions,omitempty"`
	Symptoms        []string          `json:"symptoms,omitempty"`
	ClimateContext  json.RawMessage   `json:"climate_context,omitempty"`
	Visibility      string            `json:"visibility"`
	CheckDate       string            `json:"check_date"`
	CreatedAt       string            `json:"created_at"`
	PhotoMeta       []PhotoMetaImage  `json:"photo_meta,omitempty"`
	SkinContext     *SkinContextInput `json:"skin_context,omitempty"`
}

// CoachImprovementItem matches coach JSON improvements.{tip,why}.
type CoachImprovementItem struct {
	Tip string `json:"tip"`
	Why string `json:"why"`
}

// CoachCareSuggestionItem is an in-app detailed care step after check-in.
// Richer than public Admin Skin Review soothing_tips; never exposed on /share/skin-review.
//
// Example (in-app GET /skin-checks/:id → analysis.coach):
//
//	{
//	  "slot": "morning",
//	  "step": "Chống nắng",
//	  "why": "Má đang đỏ — SPF giúp hạn chế kích thêm khi ra nắng.",
//	  "safety_note": "Tránh nặn khi vùng viêm còn sưng."
//	}
type CoachCareSuggestionItem struct {
	Slot       string `json:"slot"`                  // morning | evening | today
	Step       string `json:"step"`                  // everyday step name
	Why        string `json:"why,omitempty"`         // why it fits today
	SafetyNote string `json:"safety_note,omitempty"` // optional caution
}

// SkinCoachDetail is structured AI feedback for the daily check-in UI.
//
// In-app care (detailed): care_suggestions + routine_hints + improvements + safety.
// Public share Admin Skin Review is a separate DTO (overview / possible_causes / soothing_tips only)
// and must not include care_suggestions or full AM–PM care checklists.
type SkinCoachDetail struct {
	SummaryNotes       string                    `json:"summary_notes,omitempty"`
	Strengths          []string                  `json:"strengths,omitempty"`
	SituationSummary   string                    `json:"situation_summary,omitempty"`
	ConcernAlignment   string                    `json:"concern_alignment,omitempty"`
	SkinScoreGauges    *SkinCoachScoreGauges     `json:"skin_score_gauges,omitempty"`
	Improvements       []CoachImprovementItem    `json:"improvements,omitempty"`
	CareSuggestions    []CoachCareSuggestionItem `json:"care_suggestions,omitempty"`
	RoutineHints       []string                  `json:"routine_hints,omitempty"`
	AvoidOrPatch       []string                  `json:"avoid_or_patch,omitempty"`
	SafetyReminders    []string                  `json:"safety_reminders,omitempty"`
	MedicalDisclaimer  string                    `json:"medical_disclaimer,omitempty"`
	ProductSuggestions []ProductSuggestion       `json:"product_suggestions,omitempty"`
	ProductGuidance    []ProductGuidanceItem     `json:"product_guidance,omitempty"`
	CarePhase          string                    `json:"care_phase,omitempty"`
	// PhotoEvidence is skip | limited | ok — FE banner “Ảnh hạn chế” / skip chips.
	PhotoEvidence    string `json:"photo_evidence,omitempty"`
	PhotoLimited     bool   `json:"photo_limited,omitempty"`
	PhotoLimitedNote string `json:"photo_limited_note,omitempty"`
	// ZoneNotes is one short "trông giống" line per visible zone.
	ZoneNotes []CoachZoneNote `json:"zone_notes,omitempty"`
	// SkinScoreNotes is one short reason per gauge, including overall.
	SkinScoreNotes *SkinCoachScoreNotes `json:"skin_score_notes,omitempty"`
	// Confidence is high, medium, or low. Computed in Go from the photo and cues.
	Confidence string `json:"confidence,omitempty"`
	// NeedsMoreInfo is true when a follow-up would change the read.
	NeedsMoreInfo bool `json:"needs_more_info,omitempty"`
	// ClarifyQuestions are the follow-ups still worth asking (one question;
	// retake tips for a blurry photo may stay beside it).
	ClarifyQuestions []string `json:"clarify_questions,omitempty"`
	// CheekSideKnown is false when left/right cheek labels are unreliable (e.g.
	// web upload with no mirrored flag). FE may show «Vùng má» instead of má trái/phải.
	// Omitted on analyses saved before this field existed.
	CheekSideKnown *bool `json:"cheek_side_known,omitempty"`
	ErrorMessage   string `json:"error_message,omitempty"`
}

// CoachZoneNote is one zone the photo actually showed.
type CoachZoneNote struct {
	Zone     string `json:"zone"`
	Note     string `json:"note"`
	Severity string `json:"severity,omitempty"`
}

// SkinCoachScoreNotes explains each soft gauge, including overall.
// Stored under skin_scores.skin_score_notes, never under the numeric keys.
type SkinCoachScoreNotes struct {
	Overall   string `json:"overall,omitempty"`
	Hydration string `json:"hydration,omitempty"`
	Clarity   string `json:"clarity,omitempty"`
	Barrier   string `json:"barrier,omitempty"`
}

// SkinCoachScoreGauges exposes soft 0–1 subscores from the coach JSON (not clinical).
type SkinCoachScoreGauges struct {
	Overall   *float64 `json:"overall,omitempty"`
	Hydration *float64 `json:"hydration,omitempty"`
	Clarity   *float64 `json:"clarity,omitempty"`
	Barrier   *float64 `json:"barrier,omitempty"`
}

// SkinAnalysisSummary is the public read model for one AI analysis row.
type SkinAnalysisSummary struct {
	ID            string `json:"id"`
	SkinCheckID   string `json:"skin_check_id"`
	Status        string `json:"status"`
	ModelVersion  string `json:"model_version,omitempty"`
	PromptVersion int    `json:"prompt_version,omitempty"`
	// Coach is set for completed (full detail) or failed (error_message only) after synchronous pipeline.
	Coach *SkinCoachDetail `json:"coach,omitempty"`
}

// NewCreateSkinCheckResponse builds API payload from domain rows plus public image paths.
func NewCreateSkinCheckResponse(c *domain.SkinCheck, a *domain.SkinAnalysis, publicImageURLs []string) CreateSkinCheckResponse {
	if c == nil {
		return CreateSkinCheckResponse{}
	}
	checkD := c.CheckDate.UTC().Format("2006-01-02")
	created := c.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	conds, _ := DecodeStringSlice(c.Conditions)
	syms, _ := DecodeStringSlice(c.Symptoms)
	var climate json.RawMessage
	if len(c.ClimateContext) > 0 {
		climate = append(json.RawMessage(nil), c.ClimateContext...)
	}
	photoMeta, skinCtx := PublicPhotoMetaAndSkin(c.PhotoContext)
	sum := SkinCheckSummary{
		ID:              c.ID.String(),
		UserID:          c.UserID.String(),
		Title:           c.Title,
		UserNote:        c.UserNote,
		EnvironmentNote: c.EnvironmentNote,
		Conditions:      conds,
		Symptoms:        syms,
		ClimateContext:  climate,
		Visibility:      string(c.Visibility),
		CheckDate:       checkD,
		CreatedAt:       created,
		PhotoMeta:       photoMeta,
		SkinContext:     skinCtx,
	}
	as := mapSkinAnalysisSummary(a, c.ClientKind, WebPolishFromCheck(c))
	return CreateSkinCheckResponse{
		Check:     sum,
		Analysis:  as,
		ImageURLs: append([]string(nil), publicImageURLs...),
	}
}

// mapSkinAnalysisSummary maps DB JSON columns to a stable API shape for the mobile client.
func mapSkinAnalysisSummary(a *domain.SkinAnalysis, clientKind string, polish ...WebCoachPolish) SkinAnalysisSummary {
	if a == nil {
		return SkinAnalysisSummary{}
	}
	out := SkinAnalysisSummary{
		ID:            a.ID.String(),
		SkinCheckID:   a.SkinCheckID.String(),
		Status:        string(a.Status),
		ModelVersion:  a.ModelVersion,
		PromptVersion: a.PromptVersion,
	}
	switch a.Status {
	case domain.AnalysisStatusFailed:
		out.Coach = &SkinCoachDetail{
			ErrorMessage: strings.TrimSpace(a.ErrorMessage),
		}
	case domain.AnalysisStatusCompleted:
		out.Coach = buildCoachDetailFromDomain(a, clientKind, polish...)
	default:
		// pending / processing — coach omitted (short window if client polls later)
	}
	return out
}

// MarkAnalysisPending sets AnalysisPending from the stored row and whether the
// AI pipeline is currently down. pipelineDown comes from ai.AnalysisDown.
func MarkAnalysisPending(res *CreateSkinCheckResponse, check *domain.SkinCheck, a *domain.SkinAnalysis, pipelineDown bool) {
	if res == nil {
		return
	}
	res.AnalysisPending = AnalysisPending(check, a, pipelineDown)
}

// AnalysisPending reports whether the client should treat this check as
// "result will come later" rather than a blank coach. See CreateSkinCheckResponse.AnalysisPending.
func AnalysisPending(check *domain.SkinCheck, a *domain.SkinAnalysis, pipelineDown bool) bool {
	if a != nil && a.Status == domain.AnalysisStatusCompleted {
		return false
	}
	if a != nil && strings.TrimSpace(a.ErrorMessage) == domain.DeferredAnalysisMessage {
		return true
	}
	if pipelineDown {
		return true
	}
	if a == nil || check == nil || a.Status != domain.AnalysisStatusFailed {
		return false
	}
	if check.CreatedAt.Before(domain.AIAnalysisOutageSince) {
		return false
	}
	msg := strings.TrimSpace(a.ErrorMessage)
	return msg == "" || msg == usermsg.Generic
}

func buildCoachDetailFromDomain(a *domain.SkinAnalysis, clientKind string, polish ...WebCoachPolish) *SkinCoachDetail {
	if a == nil {
		return nil
	}
	d := &SkinCoachDetail{
		SummaryNotes: a.SummaryNotes,
	}
	if len(a.Strengths) > 0 {
		_ = json.Unmarshal(a.Strengths, &d.Strengths)
	}
	if len(a.Improvements) > 0 {
		_ = json.Unmarshal(a.Improvements, &d.Improvements)
	}
	if len(a.RoutineHints) > 0 {
		_ = json.Unmarshal(a.RoutineHints, &d.RoutineHints)
	}
	if len(a.ProductSuggestions) > 0 {
		_ = json.Unmarshal(a.ProductSuggestions, &d.ProductSuggestions)
	}
	if len(a.AvoidOrPatch) > 0 {
		_ = json.Unmarshal(a.AvoidOrPatch, &d.AvoidOrPatch)
	}
	type safetyDTO struct {
		Reminders  []string `json:"reminders"`
		Disclaimer string   `json:"disclaimer"`
	}
	var sf safetyDTO
	if len(a.SafetyFlags) > 0 {
		_ = json.Unmarshal(a.SafetyFlags, &sf)
		d.SafetyReminders = sf.Reminders
		d.MedicalDisclaimer = sf.Disclaimer
	}
	if len(a.SkinScores) > 0 {
		var scores map[string]any
		if err := json.Unmarshal(a.SkinScores, &scores); err == nil && scores != nil {
			if v, ok := scores["situation_analysis"].(string); ok {
				d.SituationSummary = v
			}
			if v, ok := scores["concern_alignment"].(string); ok {
				d.ConcernAlignment = v
			}
			d.CareSuggestions = extractCareSuggestions(scores)
			g := extractScoreGauges(scores)
			if g != nil {
				d.SkinScoreGauges = g
			}
			if v, ok := scores["care_phase"].(string); ok {
				d.CarePhase = v
			}
			if v, ok := scores["photo_evidence"].(string); ok {
				d.PhotoEvidence = strings.TrimSpace(v)
			}
			if v, ok := scores["photo_limited"].(bool); ok {
				d.PhotoLimited = v
			}
			if v, ok := scores["photo_limited_note"].(string); ok {
				d.PhotoLimitedNote = strings.TrimSpace(v)
			}
			d.ZoneNotes = extractZoneNotes(scores)
			d.SkinScoreNotes = extractSkinScoreNotes(scores)
			if v, ok := scores["confidence"].(string); ok {
				d.Confidence = strings.TrimSpace(v)
			}
			if v, ok := scores["needs_more_info"].(bool); ok {
				d.NeedsMoreInfo = v
			}
			d.ClarifyQuestions = extractStringList(scores, "clarify_questions")
			d.ProductGuidance = extractProductGuidance(scores)
			if v, ok := scores["cheek_side_known"].(bool); ok {
				d.CheekSideKnown = &v
			}
		}
	}
	// Older analyses: synthesize checklist from improvements so FE still shows "Gợi ý chăm sóc".
	if len(d.CareSuggestions) == 0 && len(d.Improvements) > 0 {
		d.CareSuggestions = careSuggestionsFromImprovements(d.Improvements)
	}
	// Old rows keep their stored JSON. Technical tokens come off first, then
	// swearing. Neither pass writes the row back.
	cleanPublicCoachDetail(d)
	cleanWebProfanityDetail(d)
	if PolishWebCoachDetail != nil && domain.NormalizeRefreshClient(clientKind) != domain.RefreshClientAndroid {
		var opt WebCoachPolish
		if len(polish) > 0 {
			opt = polish[0]
		}
		PolishWebCoachDetail(d, opt)
	}
	return d
}

// careSuggestionsFromImprovements maps legacy tip/why rows into care checklist items.
// Parses Sáng:/Tối:/AM:/PM: prefixes into morning/evening slots (same idea as AI normalize).
func careSuggestionsFromImprovements(imps []CoachImprovementItem) []CoachCareSuggestionItem {
	out := make([]CoachCareSuggestionItem, 0, len(imps))
	for _, imp := range imps {
		tip := strings.TrimSpace(imp.Tip)
		if tip == "" {
			continue
		}
		slot := "today"
		step := tip
		lower := strings.ToLower(tip)
		switch {
		case strings.HasPrefix(lower, "sáng:") || strings.HasPrefix(lower, "sang:") ||
			strings.HasPrefix(lower, "am:") || strings.HasPrefix(lower, "morning:"):
			slot = "morning"
			if i := strings.Index(tip, ":"); i >= 0 && i+1 < len(tip) {
				step = strings.TrimSpace(tip[i+1:])
			}
		case strings.HasPrefix(lower, "tối:") || strings.HasPrefix(lower, "toi:") ||
			strings.HasPrefix(lower, "pm:") || strings.HasPrefix(lower, "evening:"):
			slot = "evening"
			if i := strings.Index(tip, ":"); i >= 0 && i+1 < len(tip) {
				step = strings.TrimSpace(tip[i+1:])
			}
		}
		if step == "" {
			step = tip
		}
		out = append(out, CoachCareSuggestionItem{
			Slot: slot,
			Step: step,
			Why:  strings.TrimSpace(imp.Why),
		})
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func extractProductGuidance(scores map[string]any) []ProductGuidanceItem {
	if scores == nil {
		return nil
	}
	raw, ok := scores["product_guidance"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var list []ProductGuidanceItem
	if err := json.Unmarshal(b, &list); err != nil {
		return nil
	}
	return list
}

func extractCareSuggestions(scores map[string]any) []CoachCareSuggestionItem {
	if scores == nil {
		return nil
	}
	raw, ok := scores["care_suggestions"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var list []CoachCareSuggestionItem
	if err := json.Unmarshal(b, &list); err != nil {
		return nil
	}
	out := make([]CoachCareSuggestionItem, 0, len(list))
	for _, c := range list {
		step := strings.TrimSpace(c.Step)
		if step == "" {
			continue
		}
		slot := strings.ToLower(strings.TrimSpace(c.Slot))
		switch slot {
		case "morning", "evening", "today":
		default:
			slot = "today"
		}
		out = append(out, CoachCareSuggestionItem{
			Slot:       slot,
			Step:       step,
			Why:        strings.TrimSpace(c.Why),
			SafetyNote: strings.TrimSpace(c.SafetyNote),
		})
		if len(out) >= 5 {
			break
		}
	}
	return out
}

func extractZoneNotes(scores map[string]any) []CoachZoneNote {
	raw, ok := scores["zone_notes"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return nil
	}
	out := make([]CoachZoneNote, 0, len(items))
	for _, item := range items {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(item, &obj); err != nil {
			continue
		}
		zone, okZ := jsonStringField(obj["zone"])
		note, okN := jsonStringField(obj["note"])
		if !okZ || !okN || strings.TrimSpace(zone) == "" || strings.TrimSpace(note) == "" {
			continue
		}
		sev, _ := jsonStringField(obj["severity"])
		out = append(out, CoachZoneNote{
			Zone:     strings.TrimSpace(zone),
			Note:     strings.TrimSpace(note),
			Severity: strings.TrimSpace(sev),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractSkinScoreNotes(scores map[string]any) *SkinCoachScoreNotes {
	raw, ok := scores["skin_score_notes"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil {
		return nil
	}
	notes := &SkinCoachScoreNotes{}
	if v, ok := jsonStringField(obj["overall"]); ok {
		notes.Overall = strings.TrimSpace(v)
	}
	if v, ok := jsonStringField(obj["hydration"]); ok {
		notes.Hydration = strings.TrimSpace(v)
	}
	if v, ok := jsonStringField(obj["clarity"]); ok {
		notes.Clarity = strings.TrimSpace(v)
	}
	if v, ok := jsonStringField(obj["barrier"]); ok {
		notes.Barrier = strings.TrimSpace(v)
	}
	if notes.Overall == "" && notes.Hydration == "" && notes.Clarity == "" && notes.Barrier == "" {
		return nil
	}
	return notes
}

func extractStringList(scores map[string]any, key string) []string {
	raw, ok := scores[key]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(b, &items); err != nil {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := jsonStringField(item)
		if !ok {
			continue
		}
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractScoreGauges(scores map[string]any) *SkinCoachScoreGauges {
	if scores == nil {
		return nil
	}
	var out SkinCoachScoreGauges
	set := false
	if x, ok := numFromAny(scores["overall"]); ok {
		out.Overall = x
		set = true
	}
	if x, ok := numFromAny(scores["hydration"]); ok {
		out.Hydration = x
		set = true
	}
	if x, ok := numFromAny(scores["clarity"]); ok {
		out.Clarity = x
		set = true
	}
	if x, ok := numFromAny(scores["barrier"]); ok {
		out.Barrier = x
		set = true
	}
	if !set {
		return nil
	}
	return &out
}

func numFromAny(v any) (*float64, bool) {
	switch n := v.(type) {
	case float64:
		return ptrF64(n), true
	case float32:
		f := float64(n)
		return ptrF64(f), true
	case int:
		return ptrF64(float64(n)), true
	case int64:
		return ptrF64(float64(n)), true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return nil, false
		}
		return ptrF64(f), true
	default:
		return nil, false
	}
}

func ptrF64(f float64) *float64 {
	return &f
}

// DecodeStringSlice parses JSON array of strings from RawMessage (nil-safe).
func DecodeStringSlice(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var s []string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return s, nil
}
