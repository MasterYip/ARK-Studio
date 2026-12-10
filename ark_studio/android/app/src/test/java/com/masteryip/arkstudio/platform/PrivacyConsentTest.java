/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

public class PrivacyConsentTest {

    @Test
    public void directBuildsNeverRequireConsentGate() {
        assertFalse(PrivacyConsent.needsConsent(false, 0, PrivacyConsent.CURRENT_VERSION));
        assertFalse(PrivacyConsent.needsConsent(false, -1, PrivacyConsent.CURRENT_VERSION));
    }

    @Test
    public void storeBuildsRequireConsentUntilCurrentVersionAccepted() {
        assertTrue(PrivacyConsent.needsConsent(true, 0, PrivacyConsent.CURRENT_VERSION));
        assertTrue(PrivacyConsent.needsConsent(true, PrivacyConsent.CURRENT_VERSION - 1, PrivacyConsent.CURRENT_VERSION));
        assertFalse(PrivacyConsent.needsConsent(true, PrivacyConsent.CURRENT_VERSION, PrivacyConsent.CURRENT_VERSION));
        assertFalse(PrivacyConsent.needsConsent(true, PrivacyConsent.CURRENT_VERSION + 1, PrivacyConsent.CURRENT_VERSION));
    }
}
