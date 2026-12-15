using System;
using System.ComponentModel;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Threading;

namespace Storytime.WindowsDriver;

internal static class WindowShots
{
    private static readonly TimeSpan _restPeriod = TimeSpan.FromMilliseconds(500);
    private static readonly TimeSpan _restTimeout = TimeSpan.FromSeconds(5);

    public static string SaveWindowShot(WindowShot shot, ControlActions actions, IActionPacing pacing)
    {
        IntPtr hwnd = TitledWindows.ShowTitled(shot.Window);
        if (!NativeMethods.GetWindowRect(hwnd, out NativeMethods.WindowRect bounds))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), $"GetWindowRect of window '{shot.Window}' failed");
        }
        pacing.MoveCursorOutOfShot(Rectangle.FromLTRB(bounds.Left, bounds.Top, bounds.Right, bounds.Bottom));
        // The text is read before the capture, so the shot is never older than the text expect checks: an app can
        // still be handling the step's click when the shot is asked for (ZDEW's editor joins the tree first, then
        // fades in).
        string text = actions.WindowText(hwnd);
        Bitmap captured;
        if (shot.Rest == false)
        {
            // The rest wait can outlast a message that hides itself after a few seconds.
            captured = WindowCapture.CaptureWindow(hwnd);
        }
        else
        {
            captured = CaptureWindowAtRest(hwnd);
        }
        using (captured)
        {
            Rectangle area = new(0, 0, captured.Width, captured.Height);
            if ((NativeMethods.GetWindowLong(hwnd, NativeMethods.GwlExStyle) & NativeMethods.WsExLayered) != 0)
            {
                area = OpaqueArea(captured, shot.Window);
            }
            if (shot.Crop is not null)
            {
                Rectangle crop = new(area.X + shot.Crop.X, area.Y + shot.Crop.Y, shot.Crop.Width, shot.Crop.Height);
                if (!area.Contains(crop))
                {
                    throw new ArgumentException($"crop {shot.Crop.X},{shot.Crop.Y} {shot.Crop.Width}x{shot.Crop.Height} is not " +
                        $"inside window '{shot.Window}', which is {area.Width}x{area.Height}");
                }
                area = crop;
            }
            using Bitmap cropped = captured.Clone(area, captured.PixelFormat);
            cropped.Save(shot.Path, ImageFormat.Png);
        }
        return text;
    }

    /// <summary>
    /// Settings' page transitions send no capture frame for over 500 ms halfway through, so one still capture does
    /// not prove the window is at rest. The rest timeout ends the wait for a window that never rests, like a spinner.
    /// </summary>
    private static Bitmap CaptureWindowAtRest(IntPtr hwnd)
    {
        Bitmap latest = WindowCapture.CaptureWindow(hwnd);
        Stopwatch resting = Stopwatch.StartNew();
        while (resting.Elapsed < _restTimeout)
        {
            Thread.Sleep(_restPeriod);
            Bitmap next = WindowCapture.CaptureWindow(hwnd);
            bool same = SamePixels(latest, next);
            latest.Dispose();
            latest = next;
            if (same)
            {
                break;
            }
        }
        return latest;
    }

    internal static bool SamePixels(Bitmap first, Bitmap second)
    {
        if (first.Size != second.Size)
        {
            return false;
        }
        return PixelBytes(first).AsSpan().SequenceEqual(PixelBytes(second));
    }

    private static byte[] PixelBytes(Bitmap bitmap)
    {
        Rectangle whole = new(0, 0, bitmap.Width, bitmap.Height);
        BitmapData bits = bitmap.LockBits(whole, ImageLockMode.ReadOnly, PixelFormat.Format32bppPArgb);
        try
        {
            byte[] pixels = new byte[bits.Stride * bitmap.Height];
            Marshal.Copy(bits.Scan0, pixels, 0, pixels.Length);
            return pixels;
        }
        finally
        {
            bitmap.UnlockBits(bits);
        }
    }

    /// <summary>
    /// A layered window such as Ziti Desktop Edge's is as large as its screen's work area and draws its panel in one
    /// corner. The panel is where the pixels hide what is behind them.
    /// </summary>
    internal static Rectangle OpaqueArea(Bitmap captured, string window)
    {
        byte[] pixels = PixelBytes(captured);
        int stride = captured.Width * 4;
        int left = captured.Width;
        int top = captured.Height;
        int right = -1;
        int bottom = -1;
        for (int y = 0; y < captured.Height; y++)
        {
            for (int x = 0; x < captured.Width; x++)
            {
                if (pixels[y * stride + x * 4 + 3] == 255)
                {
                    left = Math.Min(left, x);
                    top = Math.Min(top, y);
                    right = Math.Max(right, x);
                    bottom = Math.Max(bottom, y);
                }
            }
        }
        if (right < 0)
        {
            throw new InvalidOperationException($"layered window '{window}' drew no pixel that hides what is behind it");
        }
        return Rectangle.FromLTRB(left, top, right + 1, bottom + 1);
    }
}
