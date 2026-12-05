package dev.lanbridge.mobile;

import android.app.Activity;
import android.content.Context;
import android.content.SharedPreferences;
import android.view.View;
import android.view.Window;

final class PrismTheme {
  private PrismTheme() {}

  private static SharedPreferences preferences(Context context) {
    return context.getSharedPreferences("appearance", Context.MODE_PRIVATE);
  }

  static boolean isDark(Context context) {
    return preferences(context).getBoolean("dark", false);
  }

  static void toggle(Context context) {
    preferences(context).edit().putBoolean("dark", !isDark(context)).apply();
  }

  static int color(Context context, int light, int dark) {
    return isDark(context) ? dark : light;
  }

  static void applyWindow(Activity activity) {
    Window window = activity.getWindow();
    int background = color(activity, 0xfffbf8f4, 0xff14101d);
    window.setStatusBarColor(background);
    window.setNavigationBarColor(background);
    View decor = window.getDecorView();
    int lightBars = View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR | View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR;
    int flags = decor.getSystemUiVisibility();
    decor.setSystemUiVisibility(isDark(activity) ? flags & ~lightBars : flags | lightBars);
  }
}
