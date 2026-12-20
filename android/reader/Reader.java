package dev.zoes.device;

import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.UiAutomation;
import android.graphics.Point;
import android.graphics.Rect;
import android.os.HandlerThread;
import android.os.Looper;
import android.view.Display;
import android.view.accessibility.AccessibilityNodeInfo;

import java.io.BufferedOutputStream;
import java.io.BufferedReader;
import java.io.FileDescriptor;
import java.io.FileOutputStream;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.TimeoutException;

/**
 * Reader writes the screen the way `uiautomator dump` does, as often as it is asked on its input, from one process
 * that stays connected. `uiautomator dump` starts a process and connects for each read, and a new connection has to
 * watch the screen for a second to know it is idle; one that stayed knows when it last changed.
 *
 * Android gives its screen to one such connection at a time, so this one ends after args[0] milliseconds without a
 * read, as an instrumented test would otherwise find the screen taken.
 *
 * It answers "ready" once connected, and each "dump" line with "xml <bytes>" and the dump, or "none" where
 * uiautomator would have written an error and no dump.
 */
public final class Reader {
    // What `uiautomator dump` waits for: a second with nothing changing, for ten at most.
    private static final long IDLE_MS = 1000;
    private static final long IDLE_WITHIN_MS = 10_000;
    // UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES: a screen reader the person uses stays on.
    private static final int KEEP_SERVICES = 1;

    private static final Object turn = new Object();
    private static long last = System.nanoTime();

    public static void main(String[] args) {
        final long linger = Long.parseLong(args[0]) * 1_000_000;
        // What reads the screen's nodes posts to the main looper, which a process started bare doesn't have. It runs
        // here, as in an app, and the reads are served beside it.
        Looper.prepareMainLooper();
        Thread serve = new Thread(new Runnable() {
            @Override
            public void run() {
                try {
                    serve(linger);
                } catch (Throwable t) {
                    System.exit(1);
                }
            }
        }, "zoes-reader");
        serve.start();
        Looper.loop();
    }

    private static void serve(final long linger) throws Exception {
        OutputStream out = new BufferedOutputStream(new FileOutputStream(FileDescriptor.out), 1 << 16);
        final UiAutomation ui;
        final Display display;
        try {
            ui = connect();
            display = display();
        } catch (Throwable t) {
            Throwable why = t.getCause() != null ? t.getCause() : t;
            out.write(("fail " + String.valueOf(why).replace('\n', ' ') + "\n").getBytes(StandardCharsets.UTF_8));
            out.flush();
            System.exit(1);
            return;
        }
        Thread leave = new Thread(new Runnable() {
            @Override
            public void run() {
                while (true) {
                    synchronized (turn) {
                        if (System.nanoTime() - last > linger) {
                            end(ui);
                        }
                    }
                    try {
                        Thread.sleep(250);
                    } catch (InterruptedException e) {
                        return;
                    }
                }
            }
        }, "zoes-reader-leave");
        leave.setDaemon(true);
        leave.start();

        out.write("ready\n".getBytes(StandardCharsets.UTF_8));
        out.flush();
        BufferedReader in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
        for (String line = in.readLine(); line != null; line = in.readLine()) {
            if (!line.equals("dump")) {
                continue;
            }
            synchronized (turn) {
                byte[] xml = dump(ui, display);
                if (xml == null) {
                    out.write("none\n".getBytes(StandardCharsets.UTF_8));
                } else {
                    out.write(("xml " + xml.length + "\n").getBytes(StandardCharsets.UTF_8));
                    out.write(xml);
                }
                out.flush();
                last = System.nanoTime();
            }
        }
        synchronized (turn) {
            end(ui);
        }
    }

    private static void end(UiAutomation ui) {
        try {
            UiAutomation.class.getMethod("disconnect").invoke(ui);
        } catch (Throwable ignored) {
            // The process ending frees the screen as well.
        }
        System.exit(0);
    }

    // connect is what uiautomator's own shell does to reach the screen.
    private static UiAutomation connect() throws Exception {
        HandlerThread thread = new HandlerThread("zoes-reader-events");
        thread.start();
        Object connection = Class.forName("android.app.UiAutomationConnection").getDeclaredConstructor().newInstance();
        UiAutomation ui = UiAutomation.class
                .getDeclaredConstructor(Looper.class, Class.forName("android.app.IUiAutomationConnection"))
                .newInstance(thread.getLooper(), connection);
        try {
            UiAutomation.class.getMethod("connect", int.class).invoke(ui, KEEP_SERVICES);
        } catch (NoSuchMethodException old) {
            UiAutomation.class.getMethod("connect").invoke(ui);
        }
        return ui;
    }

    private static Display display() throws Exception {
        Class<?> global = Class.forName("android.hardware.display.DisplayManagerGlobal");
        Object manager = global.getMethod("getInstance").invoke(null);
        return (Display) global.getMethod("getRealDisplay", int.class).invoke(manager, Display.DEFAULT_DISPLAY);
    }

    @SuppressWarnings("deprecation")
    private static byte[] dump(UiAutomation ui, Display display) {
        // As uiautomator does on each read: views not important for accessibility are in, and nothing read before
        // is kept, which setting this drops.
        AccessibilityServiceInfo info = ui.getServiceInfo();
        info.flags |= AccessibilityServiceInfo.FLAG_INCLUDE_NOT_IMPORTANT_VIEWS;
        ui.setServiceInfo(info);
        try {
            ui.waitForIdle(IDLE_MS, IDLE_WITHIN_MS);
        } catch (TimeoutException moving) {
            return null;
        }
        AccessibilityNodeInfo root = ui.getRootInActiveWindow();
        if (root == null) {
            return null;
        }
        Point size = new Point();
        display.getSize(size);
        StringBuilder b = new StringBuilder(1 << 16);
        b.append("<?xml version='1.0' encoding='UTF-8' standalone='yes' ?><hierarchy rotation=\"")
                .append(display.getRotation()).append("\">");
        node(b, root, 0, size.x, size.y);
        b.append("</hierarchy>");
        return b.toString().getBytes(StandardCharsets.UTF_8);
    }

    // node writes a node as uiautomator's AccessibilityNodeInfoDumper does, with the attributes it has always had,
    // and leaves out the children it leaves out: those nobody sees.
    @SuppressWarnings("deprecation")
    private static void node(StringBuilder b, AccessibilityNodeInfo n, int index, int width, int height) {
        b.append("<node index=\"").append(index).append('"');
        text(b, "text", n.getText());
        text(b, "resource-id", n.getViewIdResourceName());
        text(b, "class", n.getClassName());
        text(b, "package", n.getPackageName());
        text(b, "content-desc", n.getContentDescription());
        flag(b, "checkable", n.isCheckable());
        flag(b, "checked", n.isChecked());
        flag(b, "clickable", n.isClickable());
        flag(b, "enabled", n.isEnabled());
        flag(b, "focusable", n.isFocusable());
        flag(b, "focused", n.isFocused());
        flag(b, "scrollable", n.isScrollable());
        flag(b, "long-clickable", n.isLongClickable());
        flag(b, "password", n.isPassword());
        flag(b, "selected", n.isSelected());
        Rect r = new Rect();
        n.getBoundsInScreen(r);
        r.intersect(0, 0, width, height);
        b.append(" bounds=\"[").append(r.left).append(',').append(r.top).append("][").append(r.right).append(',')
                .append(r.bottom).append("]\">");
        int count = n.getChildCount();
        for (int i = 0; i < count; i++) {
            AccessibilityNodeInfo child = n.getChild(i);
            if (child == null) {
                continue;
            }
            if (child.isVisibleToUser()) {
                node(b, child, i, width, height);
            }
            child.recycle();
        }
        b.append("</node>");
    }

    private static void flag(StringBuilder b, String name, boolean value) {
        b.append(' ').append(name).append("=\"").append(value).append('"');
    }

    private static void text(StringBuilder b, String name, CharSequence value) {
        b.append(' ').append(name).append("=\"");
        for (int i = 0; value != null && i < value.length(); i++) {
            char c = value.charAt(i);
            if (c == 0 || c >= 0x1 && c <= 0x8 || c >= 0xB && c <= 0xC || c >= 0xE && c <= 0x1F
                    || c >= 0x7F && c <= 0x84 || c >= 0x86 && c <= 0x9F || c >= 0xFDD0 && c <= 0xFDDF
                    || c == 0xFFFE || c == 0xFFFF) {
                // What XML can't carry, uiautomator writes as a dot.
                b.append('.');
                continue;
            }
            switch (c) {
                case '&':
                    b.append("&amp;");
                    break;
                case '<':
                    b.append("&lt;");
                    break;
                case '>':
                    b.append("&gt;");
                    break;
                case '"':
                    b.append("&quot;");
                    break;
                case '\n':
                case '\r':
                case '\t':
                    b.append("&#").append((int) c).append(';');
                    break;
                default:
                    b.append(c);
            }
        }
        b.append('"');
    }
}
