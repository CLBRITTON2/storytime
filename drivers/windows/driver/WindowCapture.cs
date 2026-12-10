using System;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using FlaUI.Core.Tools;
using Vortice.Direct3D;
using Vortice.Direct3D11;
using Vortice.DXGI;
using Windows.Graphics.Capture;
using Windows.Graphics.DirectX;
using Windows.Graphics.DirectX.Direct3D11;
using WinRT;

namespace Storytime.WindowsDriver;

/// <summary>
/// Copies a window's own pixels through Windows' window capture, so nothing over the window shows in the shot, and
/// the window needs no foreground.
/// </summary>
internal static class WindowCapture
{
    private static readonly TimeSpan _frameTimeout = TimeSpan.FromSeconds(5);
    private static readonly TimeSpan _framePollInterval = TimeSpan.FromMilliseconds(20);
    private static readonly TimeSpan _stillPeriod = TimeSpan.FromMilliseconds(200);
    private static readonly TimeSpan _settleTimeout = TimeSpan.FromSeconds(2);
    private static readonly Guid _graphicsCaptureItemId = new("79C3F95B-31F7-4EC2-A464-632EF5D30760");

    [ComImport]
    [Guid("3628E81B-3CAC-4C60-B7F4-23CE0E0C3356")]
    [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IGraphicsCaptureItemInterop
    {
        IntPtr CreateForWindow([In] IntPtr window, [In] ref Guid iid);

        IntPtr CreateForMonitor([In] IntPtr monitor, [In] ref Guid iid);
    }

    [ComImport]
    [Guid("A9B3D012-3DF2-4EE3-B8D1-8695F457D3C1")]
    [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IDirect3DDxgiInterfaceAccess
    {
        IntPtr GetInterface([In] ref Guid iid);
    }

    /// <summary>Premultiplied alpha, as the capture gives it: a layered window's transparent part has alpha 0.</summary>
    public static Bitmap CaptureWindow(IntPtr hwnd)
    {
        using ID3D11Device device = D3D11.D3D11CreateDevice(DriverType.Hardware, DeviceCreationFlags.BgraSupport);
        using IDXGIDevice dxgiDevice = device.QueryInterface<IDXGIDevice>();
        Marshal.ThrowExceptionForHR(NativeMethods.CreateDirect3D11DeviceFromDXGIDevice(dxgiDevice.NativePointer, out IntPtr devicePointer));
        IDirect3DDevice captureDevice = MarshalInterface<IDirect3DDevice>.FromAbi(devicePointer);
        Marshal.Release(devicePointer);

        IGraphicsCaptureItemInterop interop = GraphicsCaptureItem.As<IGraphicsCaptureItemInterop>();
        Guid itemId = _graphicsCaptureItemId;
        IntPtr itemPointer = interop.CreateForWindow(hwnd, ref itemId);
        GraphicsCaptureItem item = GraphicsCaptureItem.FromAbi(itemPointer);
        Marshal.Release(itemPointer);
        using Direct3D11CaptureFramePool framePool = Direct3D11CaptureFramePool.CreateFreeThreaded(
            captureDevice, DirectXPixelFormat.B8G8R8A8UIntNormalized, 1, item.Size);
        using GraphicsCaptureSession session = framePool.CreateCaptureSession(item);
        session.IsCursorCaptureEnabled = false;
        session.IsBorderRequired = false;
        session.StartCapture();
        Direct3D11CaptureFrame? frame = Retry.WhileNull(() => framePool.TryGetNextFrame(), _frameTimeout, _framePollInterval).Result;
        if (frame is null)
        {
            throw new TimeoutException($"window capture of window {hwnd} gave no frame within {_frameTimeout.TotalSeconds} s");
        }
        // Window capture gives a new frame only when the window changes, so a frame no other follows within the still
        // period shows the window at rest, past an animation such as ZDEW's fading in of its editor. A window that
        // never rests (a spinner) is shot as it is when the settle time runs out.
        Stopwatch settling = Stopwatch.StartNew();
        while (settling.Elapsed < _settleTimeout)
        {
            Direct3D11CaptureFrame? newer = Retry.WhileNull(() => framePool.TryGetNextFrame(), _stillPeriod, _framePollInterval).Result;
            if (newer is null)
            {
                break;
            }
            frame.Dispose();
            frame = newer;
        }
        using (frame)
        {
            return FrameBitmap(device, frame);
        }
    }

    private static Bitmap FrameBitmap(ID3D11Device device, Direct3D11CaptureFrame frame)
    {
        IDirect3DDxgiInterfaceAccess access = frame.Surface.As<IDirect3DDxgiInterfaceAccess>();
        Guid textureId = typeof(ID3D11Texture2D).GUID;
        using ID3D11Texture2D texture = new(access.GetInterface(ref textureId));
        Texture2DDescription description = texture.Description;
        description.Usage = ResourceUsage.Staging;
        description.BindFlags = BindFlags.None;
        description.CPUAccessFlags = CpuAccessFlags.Read;
        description.MiscFlags = ResourceOptionFlags.None;
        using ID3D11Texture2D staging = device.CreateTexture2D(description);
        ID3D11DeviceContext context = device.ImmediateContext;
        context.CopyResource(staging, texture);
        int width = frame.ContentSize.Width;
        int height = frame.ContentSize.Height;
        MappedSubresource mapped = context.Map(staging, 0, MapMode.Read);
        try
        {
            Bitmap bitmap = new(width, height, PixelFormat.Format32bppPArgb);
            BitmapData bits = bitmap.LockBits(new Rectangle(0, 0, width, height), ImageLockMode.WriteOnly, bitmap.PixelFormat);
            try
            {
                byte[] row = new byte[width * 4];
                for (int y = 0; y < height; y++)
                {
                    Marshal.Copy(mapped.DataPointer + y * (int)mapped.RowPitch, row, 0, row.Length);
                    Marshal.Copy(row, 0, bits.Scan0 + y * bits.Stride, row.Length);
                }
            }
            finally
            {
                bitmap.UnlockBits(bits);
            }
            return bitmap;
        }
        finally
        {
            context.Unmap(staging, 0);
        }
    }
}
