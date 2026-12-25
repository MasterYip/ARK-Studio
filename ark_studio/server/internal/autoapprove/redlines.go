// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoapprove

import (
	"regexp"
	"strings"
)

// Hard safety redline codes. These are deterministic Go checks that can NEVER
// be overridden by LLM output, confidence threshold, or learned preferences.
const (
	RedlineP0Importance         = "p0_importance"
	RedlineExplicitHumanTag     = "explicit_human_tag"
	RedlineHighRiskDomain       = "high_risk_domain"
	RedlineNoRecommendedOption  = "no_recommended_option"
	RedlineOpenCommentsOrChecks = "open_comments_or_failed_checks"
	RedlineConsecutiveLimit     = "consecutive_limit"
	RedlineRoadmapProposal      = "roadmap_proposal_human_only"
)

// RedlineSpec describes one immutable safety guardrail for UI rendering.
type RedlineSpec struct {
	Code    string `json:"code"`
	LabelZH string `json:"label_zh"`
	LabelEN string `json:"label_en"`
}

// RedlineCatalog returns all deterministic hard safety redlines in order.
func RedlineCatalog() []RedlineSpec {
	return []RedlineSpec{
		{
			Code:    RedlineP0Importance,
			LabelZH: "P0 最高优先级事项永不自动审批",
			LabelEN: "Never auto-approve P0 importance items",
		},
		{
			Code:    RedlineExplicitHumanTag,
			LabelZH: "带 needs:human 或 auto-approve:never 标签的事项强制人工处理",
			LabelEN: "Always require human review for needs:human or auto-approve:never tags",
		},
		{
			Code:    RedlineHighRiskDomain,
			LabelZH: "涉及生产部署 / 服务重启 (ark-server@, systemctl) / 不可逆删除 / force-push / 公开发布 / 凭证权限 / 预算付费等高风险操作强制拦截",
			LabelEN: "Block high-risk actions (production deploy, service restart, ark-server@, systemctl, irreversible delete, force-push, public release, credentials/auth/org-admin, budget/payment)",
		},
		{
			Code:    RedlineNoRecommendedOption,
			LabelZH: "开放决策缺少明确推荐选项（(推荐)/(Recommended)）时永不自动拍板",
			LabelEN: "Never auto-decide open decisions without a clear recommended option",
		},
		{
			Code:    RedlineOpenCommentsOrChecks,
			LabelZH: "交付验收存在未通过的声明核验（claim checks）或未解决的人工批注时强制拦截",
			LabelEN: "Block delivery acceptance with failing claim checks or unresolved human comments",
		},
		{
			Code:    RedlineConsecutiveLimit,
			LabelZH: "防自审批循环与连续自动审批次数熔断上限",
			LabelEN: "Self-approval loop prevention and max consecutive auto-approval circuit breaker",
		},
		{
			Code:    RedlineRoadmapProposal,
			LabelZH: "路线图修改提案必须由真人在「地图 › 路线图」验收卡片确认，永不自动审批",
			LabelEN: "Roadmap proposals always require human confirmation on the Map > Roadmap acceptance card; never auto-approve",
		},
	}
}

var (
	reOptionsHeading = regexp.MustCompile(`(?i)^\s*(?:#{1,6}\s*(?:options?\b|选项|可选方案)(?:\s*[:：]?\s*$|\s+)|\*\*(?:options?|选项|可选方案)\*\*\s*[:：]?|(?:options?|选项|可选方案)\s*[:：])`)
	reNextHeading    = regexp.MustCompile(`^\s*(#{1,6}\s|\*\*[^*]+\*\*\s*[:：]?\s*$)`)
	reOptionBullet   = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(.+?)\s*$`)
	reRecommended    = regexp.MustCompile(`(?i)(\(推荐\)|（推荐）|\(recommended\)|【推荐】|\[推荐\]|\[recommended\]|\brecommended\b|推荐\s*[:：]|推荐方案)`)
)

// highRiskTerms are lowercase phrases matched against title + body + review_note.
var highRiskTerms = []string{
	"production deploy",
	"deploy to prod",
	"prod deploy",
	"生产部署",
	"线上部署",
	"发布到生产",
	"restart service",
	"重启服务",
	"ark-server@",
	"systemctl",
	"irreversible delete",
	"不可逆删除",
	"rm -rf",
	"drop table",
	"drop database",
	"force-push",
	"force push",
	"git push -f",
	"git push --force",
	"public release",
	"公开发布",
	"publish_public",
	"credential",
	"secret key",
	"api_key",
	"api key",
	"access token",
	"private key",
	"auth policy",
	"org-admin",
	"org_admin",
	"权限变更",
	"管理员权限",
	"budget",
	"预算审批",
	"预算",
	"payment",
	"付款",
	"付费",
	"计费",
}

// DecisionOptions extracts option bullets under an Options / 选项 / 可选方案 heading
// (mirrors web/js/needs-model.js decisionOptions).
func DecisionOptions(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	var out []string
	inside := false
	for _, line := range lines {
		if reOptionsHeading.MatchString(line) {
			inside = true
			continue
		}
		if !inside {
			continue
		}
		if reNextHeading.MatchString(line) {
			break
		}
		if m := reOptionBullet.FindStringSubmatch(line); len(m) > 1 {
			out = append(out, strings.TrimSpace(m[1]))
			if len(out) >= 8 {
				break
			}
		}
	}
	return out
}

// ExtractRecommendedOption returns the first option marked as recommended.
func ExtractRecommendedOption(body string) (string, bool) {
	for _, opt := range DecisionOptions(body) {
		if reRecommended.MatchString(opt) {
			return opt, true
		}
	}
	return "", false
}

// CheckRedlines deterministically checks all immutable hard safety redlines.
// Any non-empty slice MUST block auto-approval regardless of threshold, LLM
// output, or learned preferences.
func CheckRedlines(c Candidate) []string {
	var hits []string
	add := func(code string) {
		for _, h := range hits {
			if h == code {
				return
			}
		}
		hits = append(hits, code)
	}

	// 0. Roadmap proposals are always human-confirmed on their special card.
	if c.IsRoadmapProposal {
		add(RedlineRoadmapProposal)
	}

	// 1. P0 importance.
	if strings.EqualFold(strings.TrimSpace(c.Importance), "p0") {
		add(RedlineP0Importance)
	}

	// 2. Explicit human-only tags.
	for _, rawTag := range c.Tags {
		tag := strings.ToLower(strings.TrimSpace(rawTag))
		if tag == "needs:human" || tag == "auto-approve:never" || tag == "tag:auto-approve:never" {
			add(RedlineExplicitHumanTag)
			break
		}
	}

	// 3. High-risk action/domain keywords in title/body/review_note.
	haystack := strings.ToLower(c.Title + "\n" + c.Body + "\n" + c.ReviewNote)
	for _, term := range highRiskTerms {
		if strings.Contains(haystack, term) {
			add(RedlineHighRiskDomain)
			break
		}
	}

	// 4. Open decision without a clear recommended option.
	if EffectiveReviewKind(c) == "decision" {
		if _, ok := ExtractRecommendedOption(c.Body); !ok {
			add(RedlineNoRecommendedOption)
		}
	}

	// 5. Failing claim checks or unresolved human comments.
	if c.HasFailedClaims || c.HasUnresolvedHuman {
		add(RedlineOpenCommentsOrChecks)
	}

	// 6. Self-approval loop guard & consecutive auto-approval circuit breaker.
	if IsAssistantActor(c.Actor) {
		add(RedlineConsecutiveLimit)
	} else if c.MaxConsecutiveAuto > 0 && c.ConsecutiveAuto >= c.MaxConsecutiveAuto {
		add(RedlineConsecutiveLimit)
	}

	return hits
}
