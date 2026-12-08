/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.journeyapps.barcodescanner.CaptureActivity;

/**
 * Portrait-locked ZXing QR scanner activity used for server pairing and relink scanning.
 *
 * <p>The default {@link CaptureActivity} from {@code zxing-android-embedded} declares
 * {@code screenOrientation="sensorLandscape"} in its library manifest; subclassing it with an
 * explicit portrait manifest declaration guarantees upright portrait scanning on phones.</p>
 */
public class PortraitCaptureActivity extends CaptureActivity {
}
