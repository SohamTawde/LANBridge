package dev.lanbridge.mobile;

import android.animation.ValueAnimator;
import android.app.Activity;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.Typeface;
import android.view.View;
import android.view.ViewGroup;
import android.view.animation.LinearInterpolator;

// A cold-launch overlay. The WebView loads underneath and a tap skips the reveal.
final class BridgeLaunch extends View {
    private final Paint ink = new Paint(Paint.ANTI_ALIAS_FLAG);
    private final Path top = new Path();
    private final Path bottom = new Path();
    private final ValueAnimator clock = ValueAnimator.ofFloat(0, 1);
    private final boolean dark;
    private float time;

    static void show(Activity host) {
        if (!ValueAnimator.areAnimatorsEnabled()) return;
        BridgeLaunch intro = new BridgeLaunch(host);
        host.addContentView(intro, new ViewGroup.LayoutParams(-1, -1));
        intro.clock.start();
    }

    private BridgeLaunch(Activity host) {
        super(host);
        dark = PrismTheme.isDark(host);
        setBackgroundColor(dark ? 0xff14101d : 0xfffbf8f4);
        ink.setTextAlign(Paint.Align.CENTER);
        ink.setTypeface(Typeface.create("sans-serif-black", Typeface.NORMAL));
        ink.setStrokeCap(Paint.Cap.ROUND);
        top.moveTo(10, 13);
        top.cubicTo(11.8f, 15.45f, 15.45f, 15.45f, 17.54f, 13.54f);
        top.lineTo(20.54f, 10.54f);
        top.cubicTo(25.25f, 5.82f, 18.18f, -1.24f, 13.47f, 3.47f);
        top.lineTo(11.75f, 5.18f);
        android.graphics.Matrix mirror = new android.graphics.Matrix();
        mirror.setRotate(180, 12, 12);
        top.transform(mirror, bottom);
        setOnClickListener(v -> finishIntro());
        setContentDescription("LANBridge. Skip intro");
        clock.setDuration(1350);
        clock.setInterpolator(new LinearInterpolator());
        clock.addUpdateListener(a -> {
            time = (float) a.getAnimatedValue();
            setAlpha(1 - ease(.81f, 1));
            invalidate();
            if (time >= 1) finishIntro();
        });
    }

    private void finishIntro() {
        if (getParent() instanceof ViewGroup) ((ViewGroup) getParent()).removeView(this);
    }

    @Override protected void onDetachedFromWindow() {
        clock.cancel();
        super.onDetachedFromWindow();
    }

    private float ease(float from, float to) {
        float x = Math.max(0f, Math.min(1f, (time - from) / (to - from)));
        return x * x * (3 - 2 * x);
    }

    @Override protected void onDraw(Canvas c) {
        float unit = Math.min(getResources().getDisplayMetrics().density, Math.min(getWidth(), getHeight()) / 250f);
        c.translate(getWidth() / 2f, getHeight() / 2f);
        c.scale(unit, unit);
        float join = ease(0, .43f);
        float pulse = (float) Math.sin(Math.PI * ease(.34f, .68f));
        float label = ease(.32f, .63f);
        c.translate(0, -22 * label);
        ink.setStyle(Paint.Style.STROKE);
        ink.setStrokeWidth(2);
        ink.setColor(dark ? 0xff91ecce : 0xff6037ec);
        ink.setAlpha((int)(100 * pulse));
        c.drawCircle(0, 0, 39 + 15 * ease(.34f, .68f), ink);
        c.save();
        c.rotate(12 * (join - 1));
        float scale = 3.15f + .33f * pulse;
        c.scale(scale, scale);
        c.translate(-12, -12);
        ink.setStrokeWidth(2.85f);
        float offset = 7 * (1 - join);
        c.translate(offset, -offset);
        ink.setColor(dark ? 0xffb8a1ff : 0xff613bea);
        c.drawPath(top, ink);
        c.translate(-2 * offset, 2 * offset);
        ink.setColor(dark ? 0xff91ecce : 0xff241647);
        c.drawPath(bottom, ink);
        c.restore();
        ink.setStyle(Paint.Style.FILL);
        ink.setTextSize(30);
        ink.setColor(dark ? 0xfffffbf4 : 0xff241647);
        ink.setAlpha((int)(255 * label));
        c.drawText("LANBridge", 0, 98 - 12 * label, ink);
    }
}
