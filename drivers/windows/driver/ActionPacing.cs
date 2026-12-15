using System;
using System.Diagnostics;
using System.Drawing;
using System.Linq;
using System.Threading;
using System.Windows.Forms;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Input;
using FlaUI.Core.Patterns;

namespace Storytime.WindowsDriver;

/// <summary>How an action looks on the screen: at once, or as a person would do it for a recording to show.</summary>
internal interface IActionPacing
{
    void MoveCursorTo(AutomationElement control);

    void WaitUntilDropDownOpen(AutomationElement combo, AutomationElement item);

    void SetValue(IValuePattern value, string text);

    void PauseAfterKey();

    /// <summary>A control under the cursor shows its hover look in the shot.</summary>
    void MoveCursorOutOfShot(Rectangle windowBounds);
}

internal sealed class InstantPacing : IActionPacing
{
    public void MoveCursorTo(AutomationElement control)
    {
    }

    public void WaitUntilDropDownOpen(AutomationElement combo, AutomationElement item)
    {
    }

    public void SetValue(IValuePattern value, string text)
    {
        value.SetValue(text);
    }

    public void PauseAfterKey()
    {
    }

    public void MoveCursorOutOfShot(Rectangle windowBounds)
    {
        Mouse.Position = Point.Empty;
    }
}

/// <summary>The web driver's cursor move and key delay, so both drivers' videos move at one pace.</summary>
internal sealed class RecordedPacing : IActionPacing
{
    private static readonly TimeSpan _cursorMove = TimeSpan.FromMilliseconds(500);
    private static readonly TimeSpan _cursorMoveStep = TimeSpan.FromMilliseconds(16);
    private static readonly TimeSpan _keyDelay = TimeSpan.FromMilliseconds(60);
    private static readonly TimeSpan _dropDownStill = TimeSpan.FromMilliseconds(200);
    private static readonly TimeSpan _dropDownTimeout = TimeSpan.FromSeconds(1);
    private static readonly TimeSpan _dropDownPollInterval = TimeSpan.FromMilliseconds(16);
    private const int _outsideMarginPixels = 20;

    public void MoveCursorTo(AutomationElement control)
    {
        MoveCursorTo(ControlActions.CenterOf(control.BoundingRectangle));
    }

    /// <summary>
    /// A drop-down slides its items into place for about a tenth of a second after Expand returns, and the slide can
    /// start a moment late, so an item counts as placed only once it has kept still for longer than the whole slide.
    /// </summary>
    public void WaitUntilDropDownOpen(AutomationElement combo, AutomationElement item)
    {
        Rectangle previous = item.BoundingRectangle;
        Stopwatch opening = Stopwatch.StartNew();
        Stopwatch still = Stopwatch.StartNew();
        while (still.Elapsed < _dropDownStill)
        {
            if (opening.Elapsed >= _dropDownTimeout)
            {
                throw new TimeoutException($"item '{item.Properties.Name.ValueOrDefault}' of combo box " +
                    $"'{combo.Properties.AutomationId.ValueOrDefault}' (name '{combo.Properties.Name.ValueOrDefault}') " +
                    $"was still moving {opening.ElapsedMilliseconds} ms after the drop-down opened, so there is no place " +
                    $"for the cursor to glide to");
            }
            Thread.Sleep(_dropDownPollInterval);
            Rectangle current = item.BoundingRectangle;
            if (current != previous)
            {
                previous = current;
                still.Restart();
            }
        }
    }

    private static void MoveCursorTo(Point target)
    {
        Point from = Mouse.Position;
        Stopwatch gliding = Stopwatch.StartNew();
        while (gliding.Elapsed < _cursorMove)
        {
            double progress = gliding.Elapsed / _cursorMove;
            // Smoothstep, the ease-in-out curve.
            double eased = progress * progress * (3 - 2 * progress);
            Mouse.Position = new Point(
                from.X + (int)Math.Round((target.X - from.X) * eased),
                from.Y + (int)Math.Round((target.Y - from.Y) * eased));
            Thread.Sleep(_cursorMoveStep);
        }
        Mouse.Position = target;
    }

    /// <summary>A password box shows one more dot each time, as it does for a person typing.</summary>
    public void SetValue(IValuePattern value, string text)
    {
        for (int length = 1; length <= text.Length; length++)
        {
            value.SetValue(text[..length]);
            if (length < text.Length)
            {
                Thread.Sleep(_keyDelay);
            }
        }
    }

    public void PauseAfterKey()
    {
        Thread.Sleep(_keyDelay);
    }

    /// <summary>
    /// Only points on a screen count: a window attached to the tray reaches the screen's right edge, and a point past
    /// it would leave the cursor on the window. A window that fills every screen leaves the cursor where it is.
    /// </summary>
    public void MoveCursorOutOfShot(Rectangle windowBounds)
    {
        Point cursor = Mouse.Position;
        if (!windowBounds.Contains(cursor))
        {
            return;
        }
        Point[] outside =
        [
            new(windowBounds.Left - _outsideMarginPixels, cursor.Y),
            new(windowBounds.Right - 1 + _outsideMarginPixels, cursor.Y),
            new(cursor.X, windowBounds.Top - _outsideMarginPixels),
            new(cursor.X, windowBounds.Bottom - 1 + _outsideMarginPixels),
        ];
        Point[] onScreen = outside.Where(point => Screen.AllScreens.Any(screen => screen.Bounds.Contains(point))).ToArray();
        if (onScreen.Length == 0)
        {
            return;
        }
        Point nearest = onScreen.MinBy(point => Math.Abs(point.X - cursor.X) + Math.Abs(point.Y - cursor.Y));
        MoveCursorTo(nearest);
    }
}
