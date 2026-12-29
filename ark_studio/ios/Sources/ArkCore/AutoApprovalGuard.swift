// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import Foundation

/// Cross-stage Auto-Approval visibility guard ported 1:1 from Android `AutoApprovalModel.java` (T-1060):
/// ensures Stage-1 `approval` redline/shadow/executed banners NEVER bleed onto Stage-2 `acceptance`
/// cards or detail views when `delivery_acceptance` is disabled.
public enum AutoApprovalGuard {
    public struct Config: Equatable, Sendable {
        public let enabled: Bool
        public let planApproval: Bool
        public let deliveryAcceptance: Bool
        public let decisionRecommended: Bool
        public let mode: String

        public init(
            enabled: Bool = false,
            planApproval: Bool = false,
            deliveryAcceptance: Bool = false,
            decisionRecommended: Bool = false,
            mode: String = "shadow"
        ) {
            self.enabled = enabled
            self.planApproval = planApproval
            self.deliveryAcceptance = deliveryAcceptance
            self.decisionRecommended = decisionRecommended
            self.mode = mode
        }

        public static func parse(from dict: [String: Any]?) -> Config {
            guard let dict else { return Config() }
            let cfg = (dict["config"] as? [String: Any])
                ?? (dict["preferences"] as? [String: Any])
                ?? dict
            let allowed = (cfg["allowed_kinds"] as? [String: Any]) ?? cfg
            let enabled = (cfg["enabled"] as? Bool) ?? false
            let plan = (allowed["plan_approval"] as? Bool) ?? (cfg["plan_approval"] as? Bool) ?? false
            let delivery = (allowed["delivery_acceptance"] as? Bool) ?? (cfg["delivery_acceptance"] as? Bool) ?? false
            let decision = (allowed["decision_recommended"] as? Bool) ?? (cfg["decision_recommended"] as? Bool) ?? false
            let mode = (cfg["mode"] as? String) ?? "shadow"
            return Config(
                enabled: enabled,
                planApproval: plan,
                deliveryAcceptance: delivery,
                decisionRecommended: decision,
                mode: mode
            )
        }

        public func isKindAllowed(_ normalizedStage: String) -> Bool {
            guard enabled else { return false }
            switch normalizedStage {
            case "approval": return planApproval
            case "acceptance": return deliveryAcceptance
            case "decision": return decisionRecommended
            default: return false
            }
        }
    }

    public struct Record: Identifiable, Equatable, Sendable {
        public let id: String
        public let targetRef: String
        public let projectId: String
        public let reviewKind: String
        public let status: String
        public let action: String
        public let risk: String
        public let confidence: Double
        public let rationale: String
        public let redlineHits: [String]
        public let chosenOption: String
        public let updatedAt: String

        public init(
            id: String,
            targetRef: String,
            projectId: String = "",
            reviewKind: String = "",
            status: String = "",
            action: String = "",
            risk: String = "",
            confidence: Double = 0,
            rationale: String = "",
            redlineHits: [String] = [],
            chosenOption: String = "",
            updatedAt: String = ""
        ) {
            self.id = id
            self.targetRef = targetRef
            self.projectId = projectId
            self.reviewKind = AutoApprovalGuard.normalizeReviewStage(reviewKind)
            self.status = status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            self.action = action.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            self.risk = risk.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            self.confidence = confidence
            self.rationale = rationale
            self.redlineHits = redlineHits
            self.chosenOption = chosenOption
            self.updatedAt = updatedAt
        }

        public var isRedlineBlocked: Bool {
            !redlineHits.isEmpty || status == "blocked_redline" || status == "redline" || status == "blocked"
        }

        public var isPendingCooldown: Bool {
            status == "pending_cooldown" || status == "cooldown" || status == "scheduled"
        }

        public var isExecuted: Bool {
            status == "executed" || status == "auto_executed"
        }

        public static func parse(from dict: [String: Any]) -> Record? {
            let target = (dict["target_ref"] as? String)
                ?? (dict["source_uid"] as? String)
                ?? (dict["uid"] as? String)
                ?? ""
            guard !target.isEmpty else { return nil }
            let id = (dict["id"] as? String)
                ?? (dict["id"] as? NSNumber)?.stringValue
                ?? "\(target)_\((dict["updated_at"] as? String) ?? "")"
            let projectId = (dict["project_id"] as? String) ?? ""
            let rk = (dict["review_kind"] as? String)
                ?? (dict["target_kind"] as? String)
                ?? ""
            let status = (dict["status"] as? String) ?? ""
            let action = (dict["action"] as? String) ?? ""
            let risk = (dict["risk"] as? String) ?? ""
            let conf = (dict["confidence"] as? NSNumber)?.doubleValue ?? 0.0
            let rationale = (dict["rationale"] as? String) ?? ""
            let chosen = (dict["chosen_option"] as? String) ?? ""
            let updatedAt = (dict["updated_at"] as? String) ?? (dict["created_at"] as? String) ?? ""

            var hits: [String] = []
            if let arr = dict["redline_hits"] as? [Any] {
                for item in arr {
                    if let s = item as? String, !s.isEmpty {
                        hits.append(s)
                    } else if let obj = item as? [String: Any] {
                        let lbl = (obj["label_zh"] as? String)
                            ?? (obj["label_en"] as? String)
                            ?? (obj["rule_text"] as? String)
                            ?? (obj["code"] as? String)
                            ?? ""
                        if !lbl.isEmpty { hits.append(lbl) }
                    }
                }
            }
            return Record(
                id: id,
                targetRef: target,
                projectId: projectId,
                reviewKind: rk,
                status: status,
                action: action,
                risk: risk,
                confidence: conf,
                rationale: rationale,
                redlineHits: hits,
                chosenOption: chosen,
                updatedAt: updatedAt
            )
        }
    }

    public static func normalizeReviewStage(_ raw: String?) -> String {
        guard let raw else { return "" }
        switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "approval", "plan_approval", "plan": return "approval"
        case "acceptance", "delivery_acceptance", "delivery", "review": return "acceptance"
        case "decision", "decision_recommended": return "decision"
        default: return ""
        }
    }

    /// Strict cross-stage visibility guard (T-1060):
    /// - History view passes `liveStage = ""` and sees full audit history.
    /// - Live feed cards and detail pages pass the item's live stage (`approval` / `acceptance` / `decision`).
    /// - A record is shown ONLY if its normalized stage matches `liveStage` AND the active config allows that stage.
    public static func isRecordVisible(
        _ record: Record?,
        config: Config,
        liveStage: String
    ) -> Bool {
        guard let record else { return false }
        let live = normalizeReviewStage(liveStage)
        if live.isEmpty {
            return true
        }
        guard config.isKindAllowed(live) else {
            return false
        }
        let recStage = normalizeReviewStage(record.reviewKind)
        if !recStage.isEmpty && recStage != live {
            return false
        }
        return true
    }
}
