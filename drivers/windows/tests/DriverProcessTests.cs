using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Windows.Controls;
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
    private int _clicks;
    private string _picked = "";
    private string _typed = "";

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

        DriverReply reply = Send(1, "shot", new { window = _title, crop = (object?)null, path });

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

        DriverReply wholeReply = Send(1, "shot", new { window = _title, crop = (object?)null, path = wholePath });
        DriverReply cropReply = Send(2, "shot", new
        {
            window = _title,
            crop = new { x = crop.X, y = crop.Y, width = crop.Width, height = crop.Height },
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

        DriverReply reply = Send(3, "shot", new { window = _title, crop = new { x = 0, y = 0, width = 5000, height = 40 }, path });

        Assert.False(reply.Ok);
        Assert.Contains($"is not inside window '{_title}'", reply.Error);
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
        TextBox note = new() { Name = "Note" };
        note.TextChanged += (_, _) => _typed = note.Text;
        ComboBox fruit = new() { Name = "Fruit", ItemsSource = new[] { "Apples", "Pears" } };
        fruit.SelectionChanged += (_, _) => _picked = fruit.SelectedItem?.ToString() ?? "";
        StackPanel panel = new();
        panel.Children.Add(count);
        panel.Children.Add(note);
        panel.Children.Add(fruit);
        _window = new Window { Title = _title, ShowInTaskbar = false, Width = 300, Height = 200, Content = panel };
        _window.ContentRendered += (_, _) => _shown.Set();
        _window.Closed += (_, _) => _window.Dispatcher.InvokeShutdown();
        _window.Show();
        Dispatcher.Run();
    }
}
