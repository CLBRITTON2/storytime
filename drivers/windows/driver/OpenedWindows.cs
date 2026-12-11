using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Linq;
using System.Runtime.InteropServices;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Tools;
using FlaUI.UIA3;

namespace Storytime.WindowsDriver;

/// <summary>
/// The top-level windows open when the driver started, so the windows opened while exploring can be closed when the
/// explore driver stops, and a story run next starts from the same screen as a clean run.
/// </summary>
internal sealed class OpenedWindows(UIA3Automation automation)
{
    public static readonly TimeSpan CloseTimeout = TimeSpan.FromSeconds(5);
    private static readonly TimeSpan _pollInterval = TimeSpan.FromMilliseconds(250);
    private const uint _wmClose = 0x0010;
    private readonly HashSet<IntPtr> _atStart = [.. TitledWindows.TopLevelWindows()];

    /// <summary>The driver's own windows are never closed.</summary>
    public string CloseNew()
    {
        uint ownProcess = (uint)Environment.ProcessId;
        Dictionary<IntPtr, string> opened = [];
        foreach (IntPtr hwnd in TitledWindows.TopLevelWindows())
        {
            string title = TitledWindows.TitleOf(hwnd);
            NativeMethods.GetWindowThreadProcessId(hwnd, out uint process);
            if (!_atStart.Contains(hwnd) && NativeMethods.IsWindowVisible(hwnd) && title.Length > 0 && process != ownProcess)
            {
                opened[hwnd] = title;
            }
        }
        foreach (IntPtr hwnd in opened.Keys)
        {
            AutomationElement window = automation.FromHandle(hwnd);
            if (window.Patterns.Window.IsSupported)
            {
                window.Patterns.Window.Pattern.Close();
            }
            else if (!NativeMethods.PostMessage(hwnd, _wmClose, IntPtr.Zero, IntPtr.Zero))
            {
                throw new Win32Exception(Marshal.GetLastWin32Error(), $"PostMessage WM_CLOSE to window '{opened[hwnd]}' failed");
            }
        }
        Retry.WhileFalse(() => opened.Keys.All(IsGone), CloseTimeout, _pollInterval);
        List<string> lines = [];
        foreach ((IntPtr hwnd, string title) in opened)
        {
            if (IsGone(hwnd))
            {
                lines.Add($"closed \"{title}\"");
            }
            else
            {
                lines.Add($"still open {CloseTimeout.TotalSeconds} s after its Close: \"{title}\"");
            }
        }
        return string.Join('\n', lines);
    }

    /// <summary>A hidden window counts as closed, since the screen no longer shows it.</summary>
    private static bool IsGone(IntPtr hwnd)
    {
        return !NativeMethods.IsWindow(hwnd) || !NativeMethods.IsWindowVisible(hwnd);
    }
}
