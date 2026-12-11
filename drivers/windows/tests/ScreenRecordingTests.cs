using System;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Text.Json;
using System.Threading;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public class ScreenRecordingTests
{
    [Fact]
    public void FirstFrameIsTheInputStartOfGdigrabInMilliseconds()
    {
        long? firstFrame = ScreenRecording.FirstFrameMilliseconds("  Duration: N/A, start: 1797002975.329364, bitrate: 377487 kb/s");

        Assert.Equal(1797002975329, firstFrame);
    }

    [Fact]
    public void LineWithNoInputStartGivesNoFirstFrame()
    {
        Assert.Null(ScreenRecording.FirstFrameMilliseconds("Input #0, gdigrab, from 'desktop':"));
    }

    [Fact]
    public void ScreenRecordingStartsAtItsFirstFrame()
    {
        string folder = Directory.CreateTempSubdirectory("storytime-recording-").FullName;
        long beforeStart = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();

        ScreenRecording recording = ScreenRecording.Start(folder);
        long afterStart = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        Thread.Sleep(500);
        recording.Dispose();

        Assert.InRange(recording.Recording.Start, beforeStart, afterStart);
        Assert.True(new FileInfo(recording.Recording.File).Length > 0, recording.Recording.File);
        Directory.Delete(folder, true);
    }

    [Fact]
    public void DriverWithVideoNamesTheScreenRecordingOfItsAction()
    {
        string folder = Directory.CreateTempSubdirectory("storytime-driver-video-").FullName;
        ProcessStartInfo start = new(Path.Combine(AppContext.BaseDirectory, "driver.exe"))
        {
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            StandardInputEncoding = new UTF8Encoding(false),
            StandardOutputEncoding = Encoding.UTF8,
            UseShellExecute = false,
            WorkingDirectory = folder,
        };
        start.ArgumentList.Add("--video");
        start.ArgumentList.Add(folder);
        using Process driver = Process.Start(start) ?? throw new InvalidOperationException("driver.exe did not start");
        long beforeSend = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();

        driver.StandardInput.WriteLine(JsonSerializer.Serialize(new
        {
            id = 1,
            action = "launch",
            args = new { program = "cmd.exe", arguments = new[] { "/c", "echo launched> launched.txt" } },
        }));
        driver.StandardInput.Flush();
        string line = driver.StandardOutput.ReadLine() ?? throw new InvalidOperationException("driver.exe closed stdout");
        long afterReply = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        DriverReply reply = Protocol.ParseLine<DriverReply>(line);
        driver.StandardInput.Close();
        bool exited = driver.WaitForExit(15_000);
        if (!exited)
        {
            driver.Kill();
        }

        Assert.True(reply.Ok, reply.Error);
        Assert.NotNull(reply.Video);
        Assert.Equal(folder, Path.GetDirectoryName(reply.Video.File));
        Assert.InRange(reply.Video.Start, beforeSend, afterReply);
        Assert.True(exited, "driver.exe did not exit within 15 s of its stdin closing");
        Assert.True(new FileInfo(reply.Video.File).Length > 0, reply.Video.File);
        Directory.Delete(folder, true);
    }
}
