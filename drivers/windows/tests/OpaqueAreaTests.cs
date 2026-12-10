using System;
using System.Drawing;
using System.Drawing.Imaging;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public class OpaqueAreaTests
{
    [Fact]
    public void OpaqueAreaEndsAtThePixelsThatHideWhatIsBehind()
    {
        using Bitmap captured = new(100, 80, PixelFormat.Format32bppPArgb);
        using (Graphics graphics = Graphics.FromImage(captured))
        {
            graphics.Clear(Color.Transparent);
            graphics.FillRectangle(new SolidBrush(Color.FromArgb(128, Color.Red)), 0, 0, 100, 10);
            graphics.FillRectangle(Brushes.Blue, 60, 30, 25, 40);
        }

        Rectangle area = WindowShots.OpaqueArea(captured, "panel");

        Assert.Equal(new Rectangle(60, 30, 25, 40), area);
    }

    [Fact]
    public void OpaqueAreaOfAWindowThatDrewNothingFails()
    {
        using Bitmap captured = new(20, 20, PixelFormat.Format32bppPArgb);

        Assert.Throws<InvalidOperationException>(() => WindowShots.OpaqueArea(captured, "empty"));
    }
}
