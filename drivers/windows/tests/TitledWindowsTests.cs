using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Linq;
using System.Runtime.InteropServices;
using System.Threading;
using System.Windows.Forms;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public class TitledWindowsTests
{
    [Fact]
    public void FindTitledListsVisibleWindowsBeforeHiddenOnes()
    {
        string titlePart = $"storytime-test-{Guid.NewGuid()}";
        using Form hidden = new() { Text = $"{titlePart} hidden", ShowInTaskbar = false };
        using Form visible = new() { Text = $"{titlePart} visible", ShowInTaskbar = false };
        using Form other = new() { Text = "storytime-test other", ShowInTaskbar = false };
        IntPtr hiddenHandle = hidden.Handle;
        visible.Show();
        other.Show();

        IReadOnlyList<IntPtr> titled = TitledWindows.FindTitled(titlePart);

        Assert.Equal([visible.Handle, hiddenHandle], titled);
    }

    [Fact]
    public void FindTitledListsOnlyTheHiddenWindowsThatCanBeAppWindows()
    {
        string titlePart = $"storytime-test-{Guid.NewGuid()}";
        // A top-level window created without WS_POPUP always gets a caption, so the uncaptioned ones are popups.
        NativeWindow sysMenuOnly = HiddenWindow($"{titlePart} system menu", NativeMethods.WsPopup | NativeMethods.WsSysMenu, 0);
        NativeWindow appWindow = HiddenWindow($"{titlePart} app window", NativeMethods.WsPopup, NativeMethods.WsExAppWindow);
        NativeWindow toolWindow = HiddenWindow($"{titlePart} tool window", NativeMethods.WsCaption, NativeMethods.WsExToolWindow);
        NativeWindow barePopup = HiddenWindow($"{titlePart} bare popup", NativeMethods.WsPopup, 0);
        try
        {
            IReadOnlyList<IntPtr> titled = TitledWindows.FindTitled(titlePart);

            Assert.Equal(new[] { appWindow.Handle, sysMenuOnly.Handle }.Order(), titled.Order());
        }
        finally
        {
            sysMenuOnly.DestroyHandle();
            appWindow.DestroyHandle();
            toolWindow.DestroyHandle();
            barePopup.DestroyHandle();
        }
    }

    private static NativeWindow HiddenWindow(string title, int style, int exStyle)
    {
        NativeWindow window = new();
        window.CreateHandle(new CreateParams { Caption = title, Style = style, ExStyle = exStyle });
        return window;
    }

    // Outside the screen's session, IsWindowVisible stays false for a window shown from another thread.
    [SkipOutsideScreenSessionFact]
    public void ShowTitledPicksTheMainWindowThatShowsAfterAHiddenHelper()
    {
        string titlePart = $"storytime-test-{Guid.NewGuid()}";
        // The styles of Notepad's hidden GDI+ Window.
        NativeWindow helper = HiddenWindow($"GDI+ Window ({titlePart})", NativeMethods.WsPopup | NativeMethods.WsClipSiblings, 0);
        using LateMainWindow main = new($"{titlePart} main", TimeSpan.FromMilliseconds(500));
        try
        {
            IntPtr picked = TitledWindows.ShowTitled(titlePart);

            Assert.Equal(main.ShownHandle(TitledWindows.FindTimeout), picked);
        }
        finally
        {
            helper.DestroyHandle();
        }
    }

    [Fact]
    public void FindTitledFindsNothingForAnUnusedTitle()
    {
        IReadOnlyList<IntPtr> titled = TitledWindows.FindTitled($"storytime-test-{Guid.NewGuid()}");

        Assert.Empty(titled);
    }
}

/// <summary>Has its own thread and message loop, since GetWindowText from another thread waits for the window's thread to answer.</summary>
internal sealed class LateMainWindow : NativeWindow, IDisposable
{
    private readonly string _title;
    private readonly TimeSpan _delay;
    private readonly Thread _thread;
    private readonly ManualResetEventSlim _shown = new();
    private IntPtr _handle;

    public LateMainWindow(string title, TimeSpan delay)
    {
        _title = title;
        _delay = delay;
        _thread = new Thread(Run) { IsBackground = true };
        _thread.Start();
    }

    public IntPtr ShownHandle(TimeSpan timeout)
    {
        if (!_shown.Wait(timeout))
        {
            throw new TimeoutException($"window '{_title}' did not show within {timeout.TotalSeconds} s");
        }
        return _handle;
    }

    public void Dispose()
    {
        IntPtr handle = ShownHandle(TitledWindows.FindTimeout);
        if (!NativeMethods.PostMessage(handle, NativeMethods.WmClose, IntPtr.Zero, IntPtr.Zero))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), $"PostMessage WM_CLOSE to window '{_title}' failed");
        }
        _thread.Join();
        _shown.Dispose();
    }

    protected override void WndProc(ref Message m)
    {
        if (m.Msg == NativeMethods.WmDestroy)
        {
            Application.ExitThread();
        }
        base.WndProc(ref m);
    }

    private void Run()
    {
        Thread.Sleep(_delay);
        // With no caption the window cannot be picked during its creation, while it is still hidden, so the step has to
        // wait for it to show.
        CreateHandle(new CreateParams { Caption = _title, Style = NativeMethods.WsPopup | NativeMethods.WsVisible });
        _handle = Handle;
        _shown.Set();
        Application.Run();
    }
}
