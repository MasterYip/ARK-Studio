# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
#
# R8 / ProGuard rules for release builds (-ParkStoreMinify=true).

-keepattributes SourceFile,LineNumberTable
-renamesourcefileattribute SourceFile

# Keep JavaScriptInterface methods exposed to WebView pages
-keepclassmembers class * {
    @android.webkit.JavascriptInterface <methods>;
}

# Keep AppWidget provider & RemoteViews service
-keep class com.masteryip.arkstudio.BoardWidgetProvider { *; }
-keep class com.masteryip.arkstudio.BoardWidgetListService { *; }

# Keep WorkManager workers instantiated via reflection
-keep class * extends androidx.work.ListenableWorker {
    public <init>(android.content.Context, androidx.work.WorkerParameters);
}

# Keep ZXing capture activity & embedded scanner classes
-keep class com.journeyapps.barcodescanner.** { *; }
-keep class com.google.zxing.** { *; }

# Keep org.json / reflection-sensitive model classes if any
-keepclassmembers class com.masteryip.arkstudio.model.** { *; }
-keepclassmembers class com.masteryip.arkstudio.data.** { *; }
