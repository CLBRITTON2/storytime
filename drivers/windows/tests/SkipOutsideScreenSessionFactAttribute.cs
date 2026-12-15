using Xunit;

namespace Storytime.WindowsDriver.Tests;

/// <summary>
/// A fact that skips unless this process runs in the session on the screen: outside it the driver's UI Automation
/// finds no window and the cursor cannot be read, so the test hangs or fails. xunit 2 has no runtime skip, so the skip
/// is decided when xunit reads the attribute.
/// </summary>
public sealed class SkipOutsideScreenSessionFactAttribute : FactAttribute
{
    public SkipOutsideScreenSessionFactAttribute()
    {
        if (ConsoleSessions.OwnSession != ConsoleSessions.ScreenSession)
        {
            Skip = $"session {ConsoleSessions.OwnSession} is not on the screen: run it from the screen's session";
        }
    }
}
