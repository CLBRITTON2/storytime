using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Text;
using FlaUI.Core.Input;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;

namespace Storytime.WindowsDriver;

internal static class TitledWindows
{
    public static readonly TimeSpan FindTimeout = TimeSpan.FromSeconds(10);
    private static readonly TimeSpan _pollInterval = TimeSpan.FromMilliseconds(250);
    private static readonly TimeSpan _foregroundTimeout = TimeSpan.FromSeconds(3);

    /// <summary>
    /// Found with EnumWindows, since an app whose window is in the tray has no main window handle. Visible windows come
    /// before hidden ones, and a hidden one counts only when it can be an app window: a program just launched has
    /// hidden helpers, such as Notepad's `GDI+ Window (Notepad.exe)`, before its main window shows.
    /// </summary>
    public static IReadOnlyList<IntPtr> FindTitled(string titlePart)
    {
        List<IntPtr> visible = [];
        List<IntPtr> hidden = [];
        foreach (IntPtr hwnd in TopLevelWindows())
        {
            if (TitleOf(hwnd).Contains(titlePart, StringComparison.Ordinal))
            {
                if (NativeMethods.IsWindowVisible(hwnd))
                {
                    visible.Add(hwnd);
                }
                else if (CanBeAppWindow(hwnd))
                {
                    hidden.Add(hwnd);
                }
            }
        }
        visible.AddRange(hidden);
        return visible;
    }

    /// <summary>
    /// Ziti Desktop Edge's hidden window has a system menu but no caption, and the GDI+ helper is a bare popup.
    /// </summary>
    private static bool CanBeAppWindow(IntPtr hwnd)
    {
        int style = NativeMethods.GetWindowLong(hwnd, NativeMethods.GwlStyle);
        int exStyle = NativeMethods.GetWindowLong(hwnd, NativeMethods.GwlExStyle);
        bool appLike = (style & NativeMethods.WsCaption) != 0 || (style & NativeMethods.WsSysMenu) != 0
            || (exStyle & NativeMethods.WsExAppWindow) != 0;
        return appLike && (exStyle & NativeMethods.WsExToolWindow) == 0;
    }

    public static List<IntPtr> TopLevelWindows()
    {
        List<IntPtr> windows = [];
        if (!NativeMethods.EnumWindows((hwnd, _) => { windows.Add(hwnd); return true; }, IntPtr.Zero))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), "EnumWindows failed while listing the top-level windows");
        }
        return windows;
    }

    public static string TitleOf(IntPtr hwnd)
    {
        StringBuilder title = new(512);
        NativeMethods.GetWindowText(hwnd, title, title.Capacity);
        return title.ToString();
    }

    /// <summary>
    /// A minimized window is shown without taking the foreground. A hidden one is also brought to the foreground: a WPF
    /// window hidden through its Visibility draws nothing after a plain show, and Ziti Desktop Edge sets it back to
    /// Visible only when activated.
    /// </summary>
    public static IntPtr ShowTitled(string titlePart)
    {
        IReadOnlyList<IntPtr>? titled = Retry.WhileEmpty(() => FindTitled(titlePart), FindTimeout, _pollInterval).Result;
        if (titled is null || titled.Count == 0)
        {
            throw new TimeoutException($"no window whose title contains '{titlePart}' within {FindTimeout.TotalSeconds} s");
        }
        IntPtr hwnd = titled[0];
        if (NativeMethods.IsIconic(hwnd))
        {
            NativeMethods.ShowWindow(hwnd, NativeMethods.SwShowNoActivate);
        }
        else if (!NativeMethods.IsWindowVisible(hwnd))
        {
            NativeMethods.ShowWindow(hwnd, NativeMethods.SwShowNa);
            BringToForeground(hwnd, titlePart);
        }
        return hwnd;
    }

    /// <summary>For the real mouse and keyboard, which reach only the foreground window.</summary>
    public static void BringToForeground(IntPtr hwnd, string titlePart)
    {
        if (NativeMethods.GetForegroundWindow() == hwnd)
        {
            return;
        }
        // A session that signed in moments ago can have the Start menu open, and while it is open no other process may
        // take the foreground. Escape closes it, as it would for a person.
        string owner = ForegroundProcessName();
        if (owner is "SearchHost" or "StartMenuExperienceHost")
        {
            Keyboard.Type(VirtualKeyShort.ESCAPE);
            Wait.UntilInputIsProcessed();
        }
        // Windows lets a process take the foreground only after the last input event was its own. A mouse move of zero
        // is one, and unlike Alt it shows no access keys in the app. FlaUI's Mouse.MoveBy(0, 0) sends nothing, so this
        // sends the move itself. A window just shown can refuse the first try.
        INPUT[] zeroMove = [INPUT.MouseInput(new MOUSEINPUT { dwFlags = MouseEventFlags.MOUSEEVENTF_MOVE })];
        bool inFront = Retry.WhileFalse(() =>
        {
            User32.SendInput(1, zeroMove, INPUT.Size);
            NativeMethods.SetForegroundWindow(hwnd);
            return NativeMethods.GetForegroundWindow() == hwnd;
        }, _foregroundTimeout, _pollInterval).Result;
        if (!inFront)
        {
            throw new TimeoutException($"Windows did not bring the window whose title contains '{titlePart}' to the front " +
                $"within {_foregroundTimeout.TotalSeconds} s: the foreground is {ForegroundProcessName()}'s");
        }
    }

    private static string ForegroundProcessName()
    {
        NativeMethods.GetWindowThreadProcessId(NativeMethods.GetForegroundWindow(), out uint processId);
        using Process process = Process.GetProcessById((int)processId);
        return process.ProcessName;
    }
}
