using System.Drawing;
using System.Drawing.Imaging;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public class SamePixelsTests
{
    [Fact]
    public void EqualPixelsAreSame()
    {
        using Bitmap first = Filled(40, 30, Color.Teal);
        using Bitmap second = Filled(40, 30, Color.Teal);

        Assert.True(WindowShots.SamePixels(first, second));
    }

    [Fact]
    public void OneDifferentPixelDiffers()
    {
        using Bitmap first = Filled(40, 30, Color.Teal);
        using Bitmap second = Filled(40, 30, Color.Teal);
        second.SetPixel(39, 29, Color.Red);

        Assert.False(WindowShots.SamePixels(first, second));
    }

    [Fact]
    public void DifferentSizeDiffers()
    {
        using Bitmap first = Filled(40, 30, Color.Teal);
        using Bitmap second = Filled(40, 31, Color.Teal);

        Assert.False(WindowShots.SamePixels(first, second));
    }

    private static Bitmap Filled(int width, int height, Color color)
    {
        Bitmap bitmap = new(width, height, PixelFormat.Format32bppPArgb);
        using Graphics graphics = Graphics.FromImage(bitmap);
        graphics.Clear(color);
        return bitmap;
    }
}
