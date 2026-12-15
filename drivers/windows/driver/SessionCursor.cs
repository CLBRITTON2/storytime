using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using FlaUI.Core.WindowsAPI;

namespace Storytime.WindowsDriver;

/// <summary>
/// A session brought to the console with tscon starts with its cursor suppressed, so gdigrab draws no cursor. Moving
/// the cursor with SetCursorPos does not change that: only mouse input does.
/// </summary>
internal static class SessionCursor
{
    public static void MoveMouseToShowSuppressed()
    {
        CursorState before = State();
        if ((before & CursorState.CURSOR_SUPPRESSED) == 0)
        {
            return;
        }
        SendMouseMoveBy(1);
        SendMouseMoveBy(-1);
        CursorState after = State();
        if ((after & CursorState.CURSOR_SHOWING) == 0)
        {
            throw new InvalidOperationException($"the cursor of session {ConsoleSessions.OwnSession} still does not show " +
                $"after a mouse move there and back: GetCursorInfo flags {(int)after}, {(int)before} before the move");
        }
    }

    private static CursorState State()
    {
        CURSORINFO info = new() { cbSize = Marshal.SizeOf<CURSORINFO>() };
        if (!NativeMethods.GetCursorInfo(ref info))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), "GetCursorInfo failed");
        }
        return info.flags;
    }

    private static void SendMouseMoveBy(int dx)
    {
        INPUT[] move = [INPUT.MouseInput(new MOUSEINPUT { dx = dx, dwFlags = MouseEventFlags.MOUSEEVENTF_MOVE })];
        if (User32.SendInput(1, move, INPUT.Size) != 1)
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), $"SendInput of a relative mouse move by {dx} px failed");
        }
    }
}
