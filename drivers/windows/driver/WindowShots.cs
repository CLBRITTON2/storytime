using System;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;

namespace Storytime.WindowsDriver;

internal static class WindowShots
{
    public static string SaveWindowShot(WindowShot shot, ControlActions actions)
    {
        IntPtr hwnd = TitledWindows.ShowTitled(shot.Window);
        // The text is read before the capture, so the shot is never older than the text expect checks: an app can
        // still be handling the step's click when the shot is asked for (ZDEW's editor joins the tree first, then
        // fades in).
        string text = actions.WindowText(hwnd);
        using Bitmap captured = WindowCapture.CaptureWindow(hwnd);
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
        return text;
    }

    /// <summary>
    /// A layered window such as Ziti Desktop Edge's is as large as its screen's work area and draws its panel in one
    /// corner. The panel is where the pixels hide what is behind them.
    /// </summary>
    internal static Rectangle OpaqueArea(Bitmap captured, string window)
    {
        Rectangle whole = new(0, 0, captured.Width, captured.Height);
        BitmapData bits = captured.LockBits(whole, ImageLockMode.ReadOnly, PixelFormat.Format32bppPArgb);
        byte[] pixels = new byte[bits.Stride * captured.Height];
        Marshal.Copy(bits.Scan0, pixels, 0, pixels.Length);
        captured.UnlockBits(bits);
        int left = captured.Width;
        int top = captured.Height;
        int right = -1;
        int bottom = -1;
        for (int y = 0; y < captured.Height; y++)
        {
            for (int x = 0; x < captured.Width; x++)
            {
                if (pixels[y * bits.Stride + x * 4 + 3] == 255)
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
