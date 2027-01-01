package ai

import (
	"fmt"
	"strings"
)

// prependCoachActionPriority surfaces the COACH_ACTION line before USER_CONTEXT so
// small models do not bury it under long memory blocks.
func prependCoachActionPriority(userContext string) string {
	for _, line := range strings.Split(userContext, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "- COACH_ACTION:") {
			action := strings.TrimSpace(strings.TrimPrefix(trim, "- COACH_ACTION:"))
			return "⚠️ PRIORITY — apply in strengths[0] OR summary_notes: " + action + "\n\n"
		}
	}
	return ""
}

// coachMemoryTurnChecklist appends a short required checklist when USER_MEMORY
// blocks are present so the model cannot miss adherence / callback rules.
func coachMemoryTurnChecklist(userContext string) string {
	return coachTurnChecklist(userContext, false)
}

func coachMemoryTurnChecklistForVoice(userContext, clientKind string) string {
	return coachTurnChecklistForVoice(userContext, false, clientKind)
}

// coachTurnChecklist appends required pre-flight checks before JSON output.
// hasVision is true when VISION_SUMMARY_JSON was produced successfully for this turn.
// The no-argument form is the web voice (unchanged).
func coachTurnChecklist(userContext string, hasVision bool) string {
	return coachTurnChecklistForVoice(userContext, hasVision, "")
}

func coachTurnChecklistForVoice(userContext string, hasVision bool, clientKind string) string {
	firstCheckIn := strings.Contains(userContext, "first_check_in: yes")
	skinFine := strings.Contains(userContext, "today_skin: fine") || strings.Contains(userContext, "today_skin: good")
	if strings.Contains(userContext, "no saved memory yet") && !hasVision && !firstCheckIn && !skinFine {
		return ""
	}
	polite := IsAndroidCoachVoice(clientKind)
	var b strings.Builder
	b.WriteString("\n\nCOACH CHECKLIST (required — verify before JSON):\n")
	if firstCheckIn {
		b.WriteString("- FIRST CHECK-IN: never praise consistency. No \"chăm sóc da đều đặn\", \"đều đặn\", \"kiên trì\", \"duy trì đều\". Praise only today. Ignore COACH_ACTION praise.\n")
	}
	if skinFine {
		b.WriteString("- SKIN FINE/GOOD: do not ask \"muốn xem vùng đó dịu hơn không\" or \"dịu hơn\" / \"đỡ đỏ\" / \"bớt viêm\". Close by keeping today's level.\n")
	}
	if hasVision {
		if polite {
			b.WriteString("- Photo details: " + coachPhotoDetailRuleEN + " MUST open \"Mình thấy hôm nay…\" OR \"Hôm nay da bạn…\" OR \"Cái vùng … hôm nay…\" OR \"Trên ảnh mình thấy vùng …\" OR \"Có … nốt mụn/chấm thâm ở …\"; polite mình/bạn, NO tao/mày, NO profanity, NO lists/report tone.\n")
		} else {
			b.WriteString("- Chi tiết ảnh: " + coachPhotoDetailRuleVI + " Mở bằng điều nhìn thấy (\"Mày thấy hôm nay…\" OR \"Hôm nay vùng …\" OR \"Tao thấy …\" OR \"Có … nốt mụn/chấm thâm ở …\"). Warm tao/mày, mày at most 1–2 times. NO swearing, NO sarcasm, NO lists/report tone.\n")
		}
		b.WriteString("- BAN ALL vague: \"da hỗn hợp\", \"da dễ nổi mụn\", \"dễ nổi mụn\", \"da hơi khô\", \"sản phẩm nhẹ nhàng\", \"chăm sóc nhẹ\".\n")
	}
	if strings.Contains(userContext, "## Recent SkinChecks") && !firstCheckIn {
		if polite {
			b.WriteString("- HISTORY (MANDATORY): ≥1 \"So với lần trước…\" callback in situation_analysis — warm, no teasing.\n")
		} else {
			b.WriteString("- HISTORY (MANDATORY when ## Recent SkinChecks is present): ≥1 \"So với lần trước…\" callback — warm, no teasing. Do not invent a comparison.\n")
		}
	}
	if hasVision || strings.Contains(userContext, "## Recent SkinChecks") {
		if polite {
			b.WriteString("- EMOTION: warm polite mình/bạn (no sarcasm, no profanity) + useful tips + kind closing — never cold/clinical/report.\n")
		} else {
			b.WriteString("- EMOTION: warm best friend (gentle tao/mày, caring, encouraging) + useful tips + kind closing — never sarcastic, crude, or cold/clinical/report.\n")
		}
		b.WriteString("- TIPS: concrete step+region+role — NOT vague product advice.\n")
		if MaxCoachValidationRetries > 0 {
			b.WriteString(fmt.Sprintf("- Self-check: tối đa 4 ý ảnh thật từ JSON · zero banned phrases · validation will retry up to %d× if vague.\n", MaxCoachValidationRetries))
		} else {
			b.WriteString("- Self-check BEFORE output (no second chance): tối đa 4 ý ảnh thật từ JSON · zero banned phrases · concrete tips.\n")
		}
	}
	if strings.Contains(userContext, "## Routine adherence") && !firstCheckIn {
		b.WriteString("- strengths OR summary_notes: MUST mention routine adherence per COACH_ACTION (praise / simplify / encourage — no guilt).\n")
		b.WriteString("- routine_hints: count MUST match COACH_ACTION tier (low → max 3 lines; none → max 2).\n")
	}
	if strings.Contains(userContext, "## Past AI feedback votes") || strings.Contains(userContext, "## Feedback summary") {
		b.WriteString("- Do NOT repeat angles user marked 👎 in feedback history.\n")
	}
	return b.String()
}

func needsAdherenceRetry(userContext string, out *CoachStructuredOutput) bool {
	if !strings.Contains(userContext, "COACH_ACTION:") {
		return false
	}
	return !outputMentionsAdherence(FlattenCoachOutput(out))
}

func needsVisionDetailRetry(visionRaw string, out *CoachStructuredOutput) bool {
	if strings.TrimSpace(visionRaw) == "" {
		return false
	}
	if !coachMeetsVisionDetailBar(visionRaw, out) {
		return true
	}
	return needsNaturalToneRetry(out)
}

func coachMeetsVisionDetailBar(visionRaw string, out *CoachStructuredOutput) bool {
	need := RequiredVisionDetailCitations(visionRaw)
	if need == 0 {
		return true
	}
	return CountVisionDetailCitations(visionRaw, out) >= need
}

// needsCoachOutputRetry validates vision specificity, history callback, tone, and tip concreteness.
func needsCoachOutputRetry(visionRaw, userContext string, out *CoachStructuredOutput) bool {
	if strings.TrimSpace(visionRaw) != "" {
		if !coachMeetsVisionDetailBar(visionRaw, out) {
			return true
		}
		if !outputHasRequiredVisionOpener(out) {
			return true
		}
	}
	if strings.Contains(userContext, "## Recent SkinChecks") && !outputHasHistoryCallback(FlattenCoachOutput(out)) {
		return true
	}
	if needsNaturalToneRetry(out) {
		return true
	}
	return outputHasVagueTipPhrases(out) || outputHasBannedGenericLabels(FlattenCoachOutput(out))
}

// coachOutputRetryPrompt builds a validation failure appendix for coach re-generation.
func coachOutputRetryPrompt(visionRaw, userContext string, attempt int) string {
	return coachOutputRetryPromptForVoice(visionRaw, userContext, attempt, "")
}

func coachOutputRetryPromptForVoice(visionRaw, userContext string, attempt int, clientKind string) string {
	polite := IsAndroidCoachVoice(clientKind)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("\n\nVALIDATION FAILED (attempt %d/%d): Regenerate the FULL JSON.\n", attempt, MaxCoachValidationRetries))
	need := RequiredVisionDetailCitations(visionRaw)
	b.WriteString(fmt.Sprintf("- Match vision: cite at least %d photo-specific detail(s) from VISION_SUMMARY_JSON (region+cue+degree; counts OK: \"2-3 nốt đỏ ở cằm\"). Do not invent cues.\n", need))
	if polite {
		b.WriteString("- MUST open situation_analysis with \"Mình thấy hôm nay…\" OR \"Hôm nay da bạn…\" OR \"Cái vùng … hôm nay…\" OR \"Trên ảnh mình thấy vùng …\" OR \"Có … nốt mụn/chấm thâm ở …\". No tao/mày, no profanity.\n")
	} else {
		b.WriteString("- MUST open situation_analysis with something visible and say «mày» exactly once in that first sentence, e.g. \"Hôm nay má trái của mày …\" OR \"Hôm nay vùng … của mày …\". No swearing, no sarcasm.\n")
	}
	if strings.Contains(userContext, "## Recent SkinChecks") {
		if polite {
			b.WriteString("- MUST include \"So với lần trước…\" history callback (warm, no teasing).\n")
		} else {
			b.WriteString("- MUST include \"So với lần trước…\" only when history is present (warm, no teasing).\n")
		}
	}
	b.WriteString("- BAN: \"da hỗn hợp\", \"da dễ nổi mụn\", \"dễ nổi mụn\", \"sản phẩm nhẹ nhàng\", vague dryness without region.\n")
	if polite {
		b.WriteString("- Tips must be concrete (step + region + product role). Polite mình/bạn tone + useful closing. NO report tone.\n")
	} else {
		b.WriteString("- Tips must be concrete (step + region + product role). Warm tao/mày + useful closing. NO report tone, NO swearing.\n")
	}
	if strings.TrimSpace(visionRaw) != "" {
		b.WriteString("- Weave cues from VISION_SUMMARY_JSON — do not invent details not in photo.\n")
	}
	return b.String()
}

func needsNaturalToneRetry(out *CoachStructuredOutput) bool {
	if out == nil {
		return true
	}
	nat := ScoreCoachNaturalness(out)
	if nat.HasReportLikeTone || !nat.HasConversationalOpener {
		return true
	}
	if !nat.HasWarmEncouragement || !nat.HasWarmOpening || !nat.HasWarmClosing {
		return true
	}
	return outputHasGenericSkinPhrases(FlattenCoachOutput(out))
}
