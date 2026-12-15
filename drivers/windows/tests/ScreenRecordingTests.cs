using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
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

    [SkipOutsideScreenSessionFact]
    public void DriverWithVideoNamesTheScreenRecordingOfItsAction()
    {
        string folder = Directory.CreateTempSubdirectory("storytime-driver-video-").FullName;
        using Process driver = DriverProcessTests.StartDriver(folder, new[] { "--video", folder });
        long beforeSend = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();

        object launch = new { program = "cmd.exe", arguments = new[] { "/c", "echo launched> launched.txt" } };
        DriverReply reply = DriverProcessTests.SendTo(driver, 1, "launch", launch);
        long afterReply = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        bool exited = DriverProcessTests.StopDriver(driver, 15_000);

        Assert.True(reply.Ok, reply.Error);
        Assert.NotNull(reply.Video);
        Assert.Equal(folder, Path.GetDirectoryName(reply.Video.File));
        Assert.InRange(reply.Video.Start, beforeSend, afterReply);
        Assert.True(exited, "driver.exe did not exit within 15 s of its stdin closing");
        Assert.True(new FileInfo(reply.Video.File).Length > 0, reply.Video.File);
        Assert.Equal("30/1", RecordedFrameRate(reply.Video.File));
        Directory.Delete(folder, true);
    }

    [SkipOutsideScreenSessionFact]
    public void StopAfterFfmpegExitedRaisesItsExitCode()
    {
        string folder = Directory.CreateTempSubdirectory("storytime-recording-").FullName;
        HashSet<int> ffmpegsBefore = Process.GetProcessesByName("ffmpeg").Select(ffmpeg => ffmpeg.Id).ToHashSet();
        ScreenRecording recording = ScreenRecording.Start(folder);
        using Process ffmpeg = Process.GetProcessesByName("ffmpeg").Single(started => !ffmpegsBefore.Contains(started.Id));
        ffmpeg.Kill();
        ffmpeg.WaitForExit();

        InvalidOperationException error = Assert.Throws<InvalidOperationException>(recording.Dispose);

        Assert.Contains($"ffmpeg recording {recording.Recording.File} exited -1", error.Message);
        Directory.Delete(folder, true);
    }

    private static string RecordedFrameRate(string video)
    {
        ProcessStartInfo start = new("ffprobe")
        {
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
        };
        foreach (string argument in new[] { "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=r_frame_rate",
            "-of", "default=noprint_wrappers=1:nokey=1", video })
        {
            start.ArgumentList.Add(argument);
        }
        using Process probe = Process.Start(start) ?? throw new InvalidOperationException("ffprobe did not start");
        string rate = probe.StandardOutput.ReadToEnd().Trim();
        string error = probe.StandardError.ReadToEnd();
        probe.WaitForExit();
        if (probe.ExitCode != 0)
        {
            throw new InvalidOperationException($"ffprobe of {video} exited {probe.ExitCode}: {error}");
        }
        return rate;
    }
}
