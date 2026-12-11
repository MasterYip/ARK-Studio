/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

/** JVM unit tests for {@link BackNavigationPolicy} and {@link BackGate} tab-switch behavior. */
public class BackNavigationPolicyTest {

    @Test
    public void nullSignalsDefaultToButtons() {
        assertEquals(BackNavigationPolicy.Mode.BUTTONS, BackNavigationPolicy.detect(null));
    }

    @Test
    public void windowInsetsEdgeSwipeDetectsGestureMode() {
        BackNavigationPolicy.Signals leftEdge = new BackNavigationPolicy.Signals(
                true, 64, 0, 0,
                BackNavigationPolicy.NAV_MODE_THREE_BUTTON,
                BackNavigationPolicy.OEM_BUTTONS,
                BackNavigationPolicy.NAV_MODE_THREE_BUTTON
        );
        assertEquals(BackNavigationPolicy.Mode.GESTURE, BackNavigationPolicy.detect(leftEdge));

        BackNavigationPolicy.Signals rightEdge = new BackNavigationPolicy.Signals(
                true, 0, 72, 0,
                BackNavigationPolicy.NAV_MODE_UNKNOWN,
                BackNavigationPolicy.OEM_UNKNOWN,
                BackNavigationPolicy.NAV_MODE_UNKNOWN
        );
        assertEquals(BackNavigationPolicy.Mode.GESTURE, BackNavigationPolicy.detect(rightEdge));
    }

    @Test
    public void windowInsetsTappableBottomWithoutEdgeGestureDetectsButtons() {
        BackNavigationPolicy.Signals threeButton = new BackNavigationPolicy.Signals(
                true, 0, 0, 126,
                BackNavigationPolicy.NAV_MODE_GESTURAL,
                BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.NAV_MODE_GESTURAL
        );
        assertEquals(BackNavigationPolicy.Mode.BUTTONS, BackNavigationPolicy.detect(threeButton));
    }

    @Test
    public void fallsBackToAospNavigationModeWhenInsetsUnavailable() {
        BackNavigationPolicy.Signals gestural = new BackNavigationPolicy.Signals(
                false, 0, 0, 0,
                BackNavigationPolicy.NAV_MODE_GESTURAL,
                BackNavigationPolicy.OEM_UNKNOWN,
                BackNavigationPolicy.NAV_MODE_THREE_BUTTON
        );
        assertEquals(BackNavigationPolicy.Mode.GESTURE, BackNavigationPolicy.detect(gestural));

        BackNavigationPolicy.Signals twoButton = new BackNavigationPolicy.Signals(
                false, 0, 0, 0,
                BackNavigationPolicy.NAV_MODE_TWO_BUTTON,
                BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.NAV_MODE_GESTURAL
        );
        assertEquals(BackNavigationPolicy.Mode.BUTTONS, BackNavigationPolicy.detect(twoButton));

        BackNavigationPolicy.Signals threeButton = new BackNavigationPolicy.Signals(
                false, 0, 0, 0,
                BackNavigationPolicy.NAV_MODE_THREE_BUTTON,
                BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.NAV_MODE_GESTURAL
        );
        assertEquals(BackNavigationPolicy.Mode.BUTTONS, BackNavigationPolicy.detect(threeButton));
    }

    @Test
    public void fallsBackToOemFlagsAndFrameworkResource() {
        assertEquals(BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.normalizeOemGestureFlag(1, -1, -1, -1, -1));
        assertEquals(BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.normalizeOemGestureFlag(-1, 1, -1, -1, -1));
        assertEquals(BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.normalizeOemGestureFlag(-1, -1, 3, -1, -1));
        assertEquals(BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.normalizeOemGestureFlag(-1, -1, -1, 2, -1));
        assertEquals(BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.normalizeOemGestureFlag(-1, -1, -1, -1, 1));
        assertEquals(BackNavigationPolicy.OEM_BUTTONS,
                BackNavigationPolicy.normalizeOemGestureFlag(0, -1, -1, -1, -1));
        assertEquals(BackNavigationPolicy.OEM_UNKNOWN,
                BackNavigationPolicy.normalizeOemGestureFlag(-1, -1, -1, -1, -1));

        BackNavigationPolicy.Signals oemGesture = new BackNavigationPolicy.Signals(
                false, 0, 0, 0,
                BackNavigationPolicy.NAV_MODE_UNKNOWN,
                BackNavigationPolicy.OEM_GESTURE,
                BackNavigationPolicy.NAV_MODE_THREE_BUTTON
        );
        assertEquals(BackNavigationPolicy.Mode.GESTURE, BackNavigationPolicy.detect(oemGesture));

        BackNavigationPolicy.Signals resGesture = new BackNavigationPolicy.Signals(
                false, 0, 0, 0,
                BackNavigationPolicy.NAV_MODE_UNKNOWN,
                BackNavigationPolicy.OEM_UNKNOWN,
                BackNavigationPolicy.NAV_MODE_GESTURAL
        );
        assertEquals(BackNavigationPolicy.Mode.GESTURE, BackNavigationPolicy.detect(resGesture));

        BackNavigationPolicy.Signals allUnknown = new BackNavigationPolicy.Signals(
                false, 0, 0, 0,
                BackNavigationPolicy.NAV_MODE_UNKNOWN,
                BackNavigationPolicy.OEM_UNKNOWN,
                BackNavigationPolicy.NAV_MODE_UNKNOWN
        );
        assertEquals(BackNavigationPolicy.Mode.BUTTONS, BackNavigationPolicy.detect(allUnknown));
    }

    @Test
    public void backGateArmsOnceAndResetsAcrossTabSwitches() {
        BackGate gate = new BackGate();
        assertFalse(gate.press(1000L));
        // Switching tabs resets the gate so the first back on the new tab shows the hint again.
        gate.reset();
        assertFalse(gate.press(1500L));
        // Second back within 2.5s on the same tab confirms return to server list.
        assertTrue(gate.press(2800L));
    }
}
