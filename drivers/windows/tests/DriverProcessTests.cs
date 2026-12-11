using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Windows.Controls;
using System.Windows.Documents;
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
    private int _clicks;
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
        ProcessStartInfo start = new(Path.Combine(AppContext.BaseDirectory, "driver.exe"))
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            StandardInputEncoding = new UTF8Encoding(false),
            StandardOutputEncoding = Encoding.UTF8,
            UseShellExecute = false,
            WorkingDirectory = _shotFolder,
        };
        _driver = Process.Start(start) ?? throw new InvalidOperationException("driver.exe did not start");
    }

    public void Dispose()
    {
        _driver.StandardInput.Close();
        bool exited = _driver.WaitForExit(10_000);
        if (!exited)
        {
            _driver.Kill();
        }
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

    [Fact]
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

    [Fact]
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

    [Fact]
    public void ClickOnALinkThatOpensAModalWindowRepliesWhileTheWindowIsOpen()
    {
        DriverReply click = Send(1, "click", new { window = _title, id = "", name = "Open dialog" });
        DriverReply shot = Send(2, "shot", new { window = $"{_title} dialog", crop = (object?)null, mark = (object?)null, height = "", path = Path.Combine(_shotFolder, "dialog.png") });

        Assert.True(click.Ok, click.Error);
        Assert.True(shot.Ok, shot.Error);
    }

    [Fact]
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

    [Fact]
    public void ClickInvokesTheButton()
    {
        DriverReply reply = Send(1, "click", new { window = _title, id = "", name = "Count" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal(1, _window!.Dispatcher.Invoke(() => _clicks));
    }

    [Fact]
    public void TypeSetsTheTextBoxText()
    {
        DriverReply reply = Send(1, "type", new { window = _title, id = "Note", name = "", text = "Apples" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal("Apples", _window!.Dispatcher.Invoke(() => _typed));
    }

    [Fact]
    public void WindowTextHoldsTheTextBoxText()
    {
        DriverReply type = Send(1, "type", new { window = _title, id = "Note", name = "", text = "Apples" });
        DriverReply reply = Send(2, "window_text", new { window = _title });

        Assert.True(type.Ok, type.Error);
        Assert.True(reply.Ok, reply.Error);
        Assert.Empty(reply.Files);
        Assert.Contains("Apples", reply.Text);
    }

    [Fact]
    public void PickWithNoControlSelectsTheItemInTheComboBoxListingIt()
    {
        DriverReply reply = Send(1, "pick", new { window = _title, id = "", name = "", item = "Pears" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal("Pears", _window!.Dispatcher.Invoke(() => _picked));
    }

    [Fact]
    public void ShotSavesTheWindowAndReturnsItsText()
    {
        string path = Path.Combine(_shotFolder, "whole.png");

        DriverReply reply = Send(1, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "", path });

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

    [Fact]
    public void ShotWithACropSavesThatArea()
    {
        string wholePath = Path.Combine(_shotFolder, "whole.png");
        string cropPath = Path.Combine(_shotFolder, "crop.png");
        Rectangle crop = new(10, 20, 50, 40);

        DriverReply wholeReply = Send(1, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "", path = wholePath });
        DriverReply cropReply = Send(2, "shot", new
        {
            window = _title,
            crop = new { x = crop.X, y = crop.Y, width = crop.Width, height = crop.Height },
            mark = (object?)null,
            height = "",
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

    [Fact]
    public void ShotWithACropOutsideTheWindowFails()
    {
        string path = Path.Combine(_shotFolder, "outside.png");

        DriverReply reply = Send(3, "shot", new { window = _title, crop = new { x = 0, y = 0, width = 5000, height = 40 }, mark = (object?)null, height = "", path });

        Assert.False(reply.Ok);
        Assert.Contains($"is not inside window '{_title}'", reply.Error);
        Assert.False(File.Exists(path));
    }

    [Fact]
    public void ShotWithAMarkFailsSinceOnlyAWebShotTakesIt()
    {
        string path = Path.Combine(_shotFolder, "marked.png");

        DriverReply reply = Send(3, "shot", new { window = _title, crop = (object?)null, mark = new[] { "Count" }, height = "", path });

        Assert.False(reply.Ok);
        Assert.StartsWith("only a web shot takes mark", reply.Error);
        Assert.False(File.Exists(path));
    }

    [Fact]
    public void ShotWithAHeightFailsSinceOnlyAWebShotTakesIt()
    {
        string path = Path.Combine(_shotFolder, "window-height.png");

        DriverReply reply = Send(3, "shot", new { window = _title, crop = (object?)null, mark = (object?)null, height = "window", path });

        Assert.False(reply.Ok);
        Assert.StartsWith("only a web shot takes height", reply.Error);
        Assert.False(File.Exists(path));
    }

    [Fact]
    public void ClickOnAMissingControlFailsNamingTheWindowAndTheControl()
    {
        DriverReply reply = Send(4, "click", new { window = _title, id = "NoSuchControl", name = "" });

        Assert.Equal(4, reply.Id);
        Assert.False(reply.Ok);
        Assert.Contains($"window '{_title}'", reply.Error);
        Assert.Contains("AutomationId 'NoSuchControl'", reply.Error);
    }

    [Fact]
    public void ControlsListsTheControlsOfTheKind()
    {
        DriverReply reply = Send(1, "controls", new { window = _title, name = "", kind = "edit" });

        Assert.True(reply.Ok, reply.Error);
        Assert.Equal("Edit id=\"Note\" name=\"\"", reply.Text);
    }

    [Fact]
    public void ControlsWithNoFilterFails()
    {
        DriverReply reply = Send(1, "controls", new { window = _title, name = "", kind = "" });

        Assert.False(reply.Ok);
        Assert.Contains("needs a name or a kind", reply.Error);
    }

    [Fact]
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

    [Fact]
    public void UnknownActionFails()
    {
        DriverReply reply = Send(2, "wave", new { window = _title });

        Assert.False(reply.Ok);
        Assert.Contains("wave", reply.Error);
    }

    private DriverReply Send(int id, string action, object arguments)
    {
        _driver.StandardInput.WriteLine(JsonSerializer.Serialize(new { id, action, args = arguments }));
        _driver.StandardInput.Flush();
        string line = _driver.StandardOutput.ReadLine() ?? throw new InvalidOperationException("driver.exe closed stdout");
        return Protocol.ParseLine<DriverReply>(line);
    }

    private void RunFixtureWindow()
    {
        Button count = new() { Content = "Count" };
        count.Click += (_, _) => _clicks++;
        Button openFile = new() { Content = "Open file" };
        openFile.Click += (_, _) =>
        {
            OpenFileDialog picker = new() { Title = $"{_title} open" };
            if (picker.ShowDialog(_window) == true)
            {
                _opened = picker.FileName;
            }
        };
        TextBox note = new() { Name = "Note" };
        note.TextChanged += (_, _) => _typed = note.Text;
        ComboBox fruit = new() { Name = "Fruit", ItemsSource = new[] { "Apples", "Pears" } };
        fruit.SelectionChanged += (_, _) => _picked = fruit.SelectedItem?.ToString() ?? "";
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
        panel.Children.Add(count);
        panel.Children.Add(openFile);
        panel.Children.Add(note);
        panel.Children.Add(fruit);
        _window = new Window { Title = _title, ShowInTaskbar = false, Width = 300, Height = 200, Content = panel };
        _window.ContentRendered += (_, _) => _shown.Set();
        _window.Closed += (_, _) => _window.Dispatcher.InvokeShutdown();
        _window.Show();
        Dispatcher.Run();
    }
}
