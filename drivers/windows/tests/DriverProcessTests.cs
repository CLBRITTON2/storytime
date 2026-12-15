using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Windows.Controls;
using System.Windows.Documents;
using System.Windows.Interop;
using FlaUI.Core.Input;
using Microsoft.Win32;
using Window = System.Windows.Window;
using System.Windows.Threading;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

/// <summary>
/// Starts driver.exe and drives a WPF window of this process through its stdin and stdout. WPF, as Ziti Desktop Edge
/// is: an expanded WinForms combo box shows no items to UI Automation.
/// </summary>
public sealed class DriverProcessTests : IDisposable
{
    private readonly string _title = $"storytime-test-{Guid.NewGuid()}";
    private readonly string _shotFolder = Directory.CreateTempSubdirectory("storytime-test-").FullName;
    private readonly ManualResetEventSlim _shown = new();
    private readonly Thread _windowThread;
    private readonly Process _driver;
    private Window? _window;
    private Window? _dialog;
    private Button? _count;
    private TextBox? _note;
    private ComboBox? _fruit;
    private int _clicks;
    private readonly Stopwatch _sinceStart = Stopwatch.StartNew();
    private readonly List<TimeSpan> _noteChanges = new();
    private string _picked = "";
    private string _typed = "";
    private string _opened = "";

    public DriverProcessTests()
    {
        _windowThread = new Thread(RunFixtureWindow);
        _windowThread.SetApartmentState(ApartmentState.STA);
        _windowThread.Start();
        if (!_shown.Wait(TimeSpan.FromSeconds(10)))
        {
            throw new TimeoutException($"the fixture window '{_title}' did not render within 10 s");
        }
        _driver = StartDriver(_shotFolder, Array.Empty<string>());
    }

    internal static Process StartDriver(string workingFolder, string[] arguments)
    {
        ProcessStartInfo start = new(Path.Combine(AppContext.BaseDirectory, "driver.exe"))
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            StandardInputEncoding = new UTF8Encoding(false),
            StandardOutputEncoding = Encoding.UTF8,
            UseShellExecute = false,
            WorkingDirectory = workingFolder,
        };
        foreach (string argument in arguments)
        {
            start.ArgumentList.Add(argument);
        }
        return Process.Start(start) ?? throw new InvalidOperationException("driver.exe did not start");
    }

    internal static DriverReply SendTo(Process driver, int id, string action, object arguments)
    {
        driver.StandardInput.WriteLine(JsonSerializer.Serialize(new { id, action, args = arguments }));
        driver.StandardInput.Flush();
        string line = driver.StandardOutput.ReadLine() ?? throw new InvalidOperationException("driver.exe closed stdout");
        return Protocol.ParseLine<DriverReply>(line);
    }

    internal static bool StopDriver(Process driver, int timeoutMilliseconds)
    {
        driver.StandardInput.Close();
        bool exited = driver.WaitForExit(timeoutMilliseconds);
        if (!exited)
        {
            driver.Kill();
        }
        return exited;
    }

    public void Dispose()
    {
        bool exited = StopDriver(_driver, 10_000);
        _driver.Dispose();
        _dialog?.Dispatcher.Invoke(_dialog.Close);
        _window!.Dispatcher.Invoke(_window.Close);
        _windowThread.Join();
        _shown.Dispose();
        Directory.Delete(_shotFolder, true);
        if (!exited)
        {
            throw new TimeoutException("driver.exe did not exit within 10 s of its stdin closing");
        }
    }

    [SkipOutsideScreenSessionFact]
    public void LaunchStartsTheProgramInTheDriversFolder()
    {
        DriverReply reply = Send(1, "launch", new { program = "cmd.exe", arguments = new[] { "/c", "echo launched> launched.txt" } });

        Assert.True(reply.Ok, reply.Error);
        string launchedPath = Path.Combine(_shotFolder, "launched.txt");
        Stopwatch waited = Stopwatch.StartNew();
        while (!File.Exists(launchedPath) && waited.Elapsed < TimeSpan.FromSeconds(10))
        {
            Thread.Sleep(100);
        }
        Assert.Equal("launched", File.ReadAllText(launchedPath).Trim());
    }

    [SkipOutsideScreenSessionFact]
    public void LaunchStartsARelativeProgramFromTheDriversFolder()
    {
        Directory.CreateDirectory(Path.Combine(_shotFolder, "sub"));
        File.WriteAllText(Path.Combine(_shotFolder, "sub", "write.cmd"), "@echo relative> relative.txt\r\n");

        DriverReply reply = Send(1, "launch", new { program = "sub/write.cmd", arguments = Array.Empty<string>() });

        Assert.True(reply.Ok, reply.Error);
        string relativePath = Path.Combine(_shotFolder, "relative.txt");
        Stopwatch waited = Stopwatch.StartNew();
        while (!File.Exists(relativePath) && waited.Elapsed < TimeSpan.FromSeconds(10))
        {
            Thread.Sleep(100);
        }
        Assert.Equal("relative", File.ReadAllText(relativePath).Trim());
    }

    [SkipOutsideScreenSessionFact]
    public void ClickOnALinkThatOpensAModalWindowRepliesWhileTheWindowIsOpen()
    {
        DriverReply click = Send(1, "click", new { window = _title, id = "", name = "Open dialog" });
        DriverReply shot = Send(2, "shot", new { window = $"{_title} dialog", crop = (object?)null, mark = (object?)null, height = "", rest = (bool?)null, path = Path.Combine(_shotFolder, "dialog.png") });

        Assert.True(click.Ok, click.Error);
        Assert.True(shot.Ok, shot.Error);
    }

    [SkipOutsideScreenSessionFact]
    public void TypeIntoTheFileNameOfAFileDialogOpensThatFile()
    {
        string file = Path.Combine(_shotFolder, "picked.jwt");
        File.WriteAllText(file, "jwt");

        DriverReply click = Send(1, "click", new { window = _title, id = "", name = "Open file" });
        DriverReply type = Send(2, "type", new { window = $"{_title} open", id = "1148", name = "", text = file + "\n" });

        Assert.True(click.Ok, click.Error);
        Assert.True(type.Ok, type.Error);
        Assert.True(SpinWait.SpinUntil(() => _window!.Dispatcher.Invoke(() => _opened) == file, TimeSpan.FromSeconds(5)),
            $"the file dialog did not open '{file}' within 5 s");
    }

    [SkipOutsideScreenSessionFact]
    public void ClickInvokesTheButton()
    {
        DriverReply reply = Send(1, "click", new { window = _title, id = "", name = "Count" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal(1, _window!.Dispatcher.Invoke(() => _clicks));
    }

    [SkipOutsideScreenSessionFact]
    public void TypeSetsTheTextBoxText()
    {
        DriverReply reply = Send(1, "type", new { window = _title, id = "Note", name = "", text = "Apples" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal("Apples", _window!.Dispatcher.Invoke(() => _typed));
    }

    [SkipOutsideScreenSessionFact]
    public void WindowTextHoldsTheTextBoxText()
    {
        DriverReply type = Send(1, "type", new { window = _title, id = "Note", name = "", text = "Apples" });
        DriverReply reply = Send(2, "window_text", new { window = _title });

        Assert.True(type.Ok, type.Error);
        Assert.True(reply.Ok, reply.Error);
        Assert.Empty(reply.Files);
        Assert.Contains("Apples", reply.Text);
    }

    [SkipOutsideScreenSessionFact]
    public void PickWithNoControlSelectsTheItemInTheComboBoxListingIt()
    {
        DriverReply reply = Send(1, "pick", new { window = _title, id = "", name = "", item = "Pears" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal("Pears", _window!.Dispatcher.Invoke(() => _picked));
    }

    [SkipOutsideScreenSessionFact]
    public void ShotSavesTheWindowAndReturnsItsText()
    {
        string path = Path.Combine(_shotFolder, "whole.png");

        DriverReply reply = Send(1, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "", rest = (bool?)null, path });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal([path], reply.Files);
        Assert.Contains("Count", reply.Text);
        using Bitmap saved = new(path);
        HashSet<int> colors = [];
        for (int x = 0; x < saved.Width; x += 4)
        {
            colors.Add(saved.GetPixel(x, saved.Height / 4).ToArgb());
        }
        Assert.True(colors.Count > 1, $"the {saved.Width}x{saved.Height} shot is one colour across its upper part");
    }

    [SkipOutsideScreenSessionFact]
    public void ShotWithACropSavesThatArea()
    {
        string wholePath = Path.Combine(_shotFolder, "whole.png");
        string cropPath = Path.Combine(_shotFolder, "crop.png");
        Rectangle crop = new(10, 20, 50, 40);

        DriverReply wholeReply = Send(1, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "", rest = (bool?)null, path = wholePath });
        DriverReply cropReply = Send(2, "shot", new
        {
            window = _title,
            crop = new { x = crop.X, y = crop.Y, width = crop.Width, height = crop.Height },
            mark = (object?)null,
            height = "",
            rest = (bool?)null,
            path = cropPath,
        });

        Assert.True(wholeReply.Ok, wholeReply.Error);
        Assert.True(cropReply.Ok, cropReply.Error);
        using Bitmap whole = new(wholePath);
        using Bitmap saved = new(cropPath);
        Assert.Equal(crop.Size, saved.Size);
        Assert.True(SameArea(whole, crop.Location, saved), "the crop differs from the whole shot at 10,20");
        Assert.False(SameArea(whole, Point.Empty, saved), "the crop also matches the whole shot at 0,0, so it does not show the offset");
    }

    private static bool SameArea(Bitmap whole, Point origin, Bitmap area)
    {
        for (int y = 0; y < area.Height; y++)
        {
            for (int x = 0; x < area.Width; x++)
            {
                if (whole.GetPixel(origin.X + x, origin.Y + y) != area.GetPixel(x, y))
                {
                    return false;
                }
            }
        }
        return true;
    }

    [SkipOutsideScreenSessionFact]
    public void ShotWithACropOutsideTheWindowFails()
    {
        string path = Path.Combine(_shotFolder, "outside.png");

        DriverReply reply = Send(3, "shot", new { window = _title, crop = new { x = 0, y = 0, width = 5000, height = 40 }, mark = (object?)null, height = "", rest = (bool?)null, path });

        Assert.False(reply.Ok);
        Assert.Contains($"is not inside window '{_title}'", reply.Error);
        Assert.False(File.Exists(path));
    }

    [SkipOutsideScreenSessionFact]
    public void ShotWithAMarkFailsSinceOnlyAWebShotTakesIt()
    {
        string path = Path.Combine(_shotFolder, "marked.png");

        DriverReply reply = Send(3, "shot", new { window = _title, crop = (object?)null, mark = new[] { "Count" }, height = "", rest = (bool?)null, path });

        Assert.False(reply.Ok);
        Assert.StartsWith("only a web shot takes mark", reply.Error);
        Assert.False(File.Exists(path));
    }

    [SkipOutsideScreenSessionFact]
    public void ShotWithAHeightFailsSinceOnlyAWebShotTakesIt()
    {
        string path = Path.Combine(_shotFolder, "window-height.png");

        DriverReply reply = Send(3, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "window", rest = (bool?)null, path });

        Assert.False(reply.Ok);
        Assert.StartsWith("only a web shot takes height", reply.Error);
        Assert.False(File.Exists(path));
    }

    [SkipOutsideScreenSessionFact]
    public void ShotWithRestFalseCapturesAWindowThatNeverRestsWithoutTheRestWait()
    {
        string tickingTitle = $"{_title} ticking";
        Window ticking = _window!.Dispatcher.Invoke(() =>
        {
            TextBlock clock = new();
            Window shown = new() { Title = tickingTitle, ShowInTaskbar = false, Width = 200, Height = 100, Content = clock };
            DispatcherTimer tick = new() { Interval = TimeSpan.FromMilliseconds(100) };
            tick.Tick += (_, _) => clock.Text = _sinceStart.ElapsedMilliseconds.ToString();
            tick.Start();
            shown.Closed += (_, _) => tick.Stop();
            shown.Show();
            return shown;
        });
        string atOncePath = Path.Combine(_shotFolder, "at-once.png");
        string restedPath = Path.Combine(_shotFolder, "rested.png");

        Stopwatch atOnce = Stopwatch.StartNew();
        DriverReply atOnceReply = Send(1, "shot", new { window = tickingTitle, crop = (object?)null, mark = (object?)null, height = "", rest = false, path = atOncePath });
        TimeSpan atOnceTook = atOnce.Elapsed;
        Stopwatch rested = Stopwatch.StartNew();
        DriverReply restedReply = Send(2, "shot", new { window = tickingTitle, crop = (object?)null, mark = (object?)null, height = "", rest = (bool?)null, path = restedPath });
        TimeSpan restedTook = rested.Elapsed;
        ticking.Dispatcher.Invoke(ticking.Close);

        Assert.True(atOnceReply.Ok, atOnceReply.Error);
        Assert.True(restedReply.Ok, restedReply.Error);
        Assert.True(File.Exists(atOncePath), $"the shot with rest false saved no {atOncePath}");
        Assert.True(atOnceTook < TimeSpan.FromSeconds(3.5),
            $"the shot with rest false took {atOnceTook.TotalMilliseconds} ms, so it waited for the window to rest");
        Assert.True(restedTook >= TimeSpan.FromSeconds(5),
            $"the shot with no rest took {restedTook.TotalMilliseconds} ms, under the 5 s rest wait of a window that never rests");
    }

    [SkipOutsideScreenSessionFact]
    public void ClickOnAMissingControlFailsNamingTheWindowAndTheControl()
    {
        DriverReply reply = Send(4, "click", new { window = _title, id = "NoSuchControl", name = "" });

        Assert.Equal(4, reply.Id);
        Assert.False(reply.Ok);
        Assert.Contains($"window '{_title}'", reply.Error);
        Assert.Contains("AutomationId 'NoSuchControl'", reply.Error);
    }

    [SkipOutsideScreenSessionFact]
    public void ControlsListsTheControlsOfTheKind()
    {
        DriverReply reply = Send(1, "controls", new { window = _title, name = "", kind = "edit" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal("Edit id=\"Note\" name=\"\"", reply.Text);
    }

    [SkipOutsideScreenSessionFact]
    public void ControlsWithNoFilterFails()
    {
        DriverReply reply = Send(1, "controls", new { window = _title, name = "", kind = "" });

        Assert.False(reply.Ok);
        Assert.Contains("needs a name or a kind", reply.Error);
    }

    [SkipOutsideScreenSessionFact]
    public void CloseOpenedWindowsClosesOnlyTheWindowsOpenedAfterTheDriverStarted()
    {
        string laterTitle = $"{_title} later";
        // A reply means the driver has started, and noted the windows open at its start.
        DriverReply started = Send(1, "controls", new { window = _title, name = "", kind = "edit" });
        Assert.True(started.Ok, started.Error);
        Window later = _window!.Dispatcher.Invoke(() =>
        {
            Window shown = new() { Title = laterTitle, ShowInTaskbar = false, Width = 200, Height = 100 };
            shown.Show();
            return shown;
        });

        DriverReply reply = Send(2, "close_opened_windows", new { });

        Assert.True(reply.Ok, reply.Error);
        Assert.Contains($"closed \"{laterTitle}\"", reply.Text);
        Assert.DoesNotContain($"\"{_title}\"", reply.Text);
        Assert.False(later.Dispatcher.Invoke(() => later.IsVisible));
        Assert.True(_window.Dispatcher.Invoke(() => _window.IsVisible));
    }

    [SkipOutsideScreenSessionFact]
    public void UnknownActionFails()
    {
        DriverReply reply = Send(2, "wave", new { window = _title });

        Assert.False(reply.Ok);
        Assert.Contains("wave", reply.Error);
    }

    [SkipOutsideScreenSessionFact]
    public void RecordedActionsArePacedAsAPersonWould()
    {
        string videoFolder = Directory.CreateTempSubdirectory("storytime-driver-video-").FullName;
        using Process recorded = StartDriver(_shotFolder, new[] { "--video", videoFolder });

        Stopwatch clicking = Stopwatch.StartNew();
        DriverReply click = SendTo(recorded, 1, "click", new { window = _title, id = "", name = "Count" });
        TimeSpan clickTook = clicking.Elapsed;
        System.Drawing.Point afterClick = Mouse.Position;
        DriverReply type = SendTo(recorded, 2, "type", new { window = _title, id = "Note", name = "", text = "Apples" });
        System.Drawing.Point afterType = Mouse.Position;
        DriverReply shot = SendTo(recorded, 3, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "", rest = (bool?)null, path = Path.Combine(_shotFolder, "recorded.png") });
        System.Drawing.Point afterShot = Mouse.Position;
        DriverReply pick = SendTo(recorded, 4, "pick", new { window = _title, id = "Fruit", name = "", item = "Pears" });
        System.Drawing.Point afterPick = Mouse.Position;
        bool exited = StopDriver(recorded, 15_000);

        Assert.True(click.Ok, click.Error);
        Assert.True(type.Ok, type.Error);
        Assert.True(shot.Ok, shot.Error);
        Assert.True(pick.Ok, pick.Error);
        Assert.True(exited, "driver.exe did not exit within 15 s of its stdin closing");
        Rectangle countBounds = ScreenBounds(_count!);
        Assert.True(countBounds.Contains(afterClick), $"the cursor is at {afterClick} after the click, not on Count at {countBounds}");
        Rectangle noteBounds = ScreenBounds(_note!);
        Assert.True(noteBounds.Contains(afterType), $"the cursor is at {afterType} after the type, not on Note at {noteBounds}");
        Assert.Equal("Apples", _window!.Dispatcher.Invoke(() => _typed));
        Assert.True(clickTook >= TimeSpan.FromMilliseconds(500),
            $"the click replied after {clickTook.TotalMilliseconds} ms, before the 500 ms glide");
        TimeSpan[] changes = _window.Dispatcher.Invoke(() => _noteChanges.ToArray());
        Assert.Equal("Apples".Length, changes.Length);
        TimeSpan[] gaps = changes.Zip(changes.Skip(1), (earlier, later) => later - earlier).ToArray();
        Assert.All(gaps, gap => Assert.True(gap >= TimeSpan.FromMilliseconds(50),
            $"Note changed {gap.TotalMilliseconds} ms after the change before"));
        IntPtr hwnd = _window.Dispatcher.Invoke(() => new WindowInteropHelper(_window).Handle);
        Assert.True(NativeMethods.GetWindowRect(hwnd, out NativeMethods.WindowRect windowRect));
        Rectangle windowBounds = Rectangle.FromLTRB(windowRect.Left, windowRect.Top, windowRect.Right, windowRect.Bottom);
        Assert.False(windowBounds.Contains(afterShot), $"the cursor is at {afterShot} after the shot, still over the window at {windowBounds}");
        Rectangle besideWindow = Rectangle.Inflate(windowBounds, 21, 21);
        Assert.True(besideWindow.Contains(afterShot), $"the cursor is at {afterShot} after the shot, not beside the window at {windowBounds}");
        Assert.Equal("Pears", _window.Dispatcher.Invoke(() => _picked));
        Rectangle fruitBounds = ScreenBounds(_fruit!);
        Assert.True(afterPick.Y >= fruitBounds.Bottom, $"the cursor is at {afterPick}, not below Fruit at {fruitBounds}");
        Directory.Delete(videoFolder, true);
    }

    [SkipOutsideScreenSessionFact]
    public void RecordedPickFailsWhenTheDropDownNeverKeepsStill()
    {
        string videoFolder = Directory.CreateTempSubdirectory("storytime-driver-video-").FullName;
        using Process recorded = StartDriver(_shotFolder, new[] { "--video", videoFolder });

        DriverReply pick = SendTo(recorded, 1, "pick", new { window = _title, id = "Drifting", name = "", item = "Leaves" });
        bool exited = StopDriver(recorded, 15_000);

        Assert.False(pick.Ok, "the pick replied ok while its item kept moving");
        Assert.Contains("item 'Leaves' of combo box 'Drifting'", pick.Error);
        Assert.Matches(@"still moving \d+ ms after the drop-down opened", pick.Error);
        Assert.True(exited, "driver.exe did not exit within 15 s of its stdin closing");
        Directory.Delete(videoFolder, true);
    }

    private Rectangle ScreenBounds(System.Windows.FrameworkElement element)
    {
        return _window!.Dispatcher.Invoke(() =>
        {
            System.Windows.Point topLeft = element.PointToScreen(new System.Windows.Point(0, 0));
            System.Windows.Point bottomRight = element.PointToScreen(new System.Windows.Point(element.ActualWidth, element.ActualHeight));
            return Rectangle.FromLTRB((int)topLeft.X, (int)topLeft.Y, (int)bottomRight.X, (int)bottomRight.Y);
        });
    }

    private DriverReply Send(int id, string action, object arguments)
    {
        return SendTo(_driver, id, action, arguments);
    }

    private void RunFixtureWindow()
    {
        _count = new Button { Content = "Count" };
        _count.Click += (_, _) => _clicks++;
        Button openFile = new() { Content = "Open file" };
        openFile.Click += (_, _) =>
        {
            OpenFileDialog picker = new() { Title = $"{_title} open" };
            if (picker.ShowDialog(_window) == true)
            {
                _opened = picker.FileName;
            }
        };
        _note = new TextBox { Name = "Note" };
        _note.TextChanged += (_, _) =>
        {
            _typed = _note.Text;
            _noteChanges.Add(_sinceStart.Elapsed);
        };
        _fruit = new ComboBox { Name = "Fruit", ItemsSource = new[] { "Apples", "Pears" } };
        _fruit.SelectionChanged += (_, _) => _picked = _fruit.SelectedItem?.ToString() ?? "";
        ComboBoxItem leaves = new() { Content = "Leaves" };
        ComboBox drifting = new() { Name = "Drifting", Items = { leaves } };
        DispatcherTimer drift = new() { Interval = TimeSpan.FromMilliseconds(30) };
        drift.Tick += (_, _) => leaves.Margin = new System.Windows.Thickness(10 - leaves.Margin.Left, 0, 0, 0);
        drift.Start();
        Hyperlink openDialog = new(new Run("Open dialog"));
        openDialog.Click += (_, _) =>
        {
            _dialog = new Window { Title = $"{_title} dialog", Owner = _window, ShowInTaskbar = false, Width = 200, Height = 100 };
            _dialog.ShowDialog();
        };
        TextBlock links = new();
        links.Inlines.Add("To pick a file: ");
        links.Inlines.Add(openDialog);
        StackPanel panel = new();
        panel.Children.Add(links);
        panel.Children.Add(_count);
        panel.Children.Add(openFile);
        panel.Children.Add(_note);
        panel.Children.Add(_fruit);
        panel.Children.Add(drifting);
        // Shown activated from a process that cannot take the foreground, the window misses the driver's real mouse click.
        _window = new Window { Title = _title, ShowInTaskbar = false, ShowActivated = false, Width = 300, Height = 200, Content = panel };
        _window.ContentRendered += (_, _) => _shown.Set();
        _window.Closed += (_, _) => _window.Dispatcher.InvokeShutdown();
        _window.Show();
        Dispatcher.Run();
    }
}
