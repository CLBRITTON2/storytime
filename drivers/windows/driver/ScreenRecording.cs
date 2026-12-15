using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Text.RegularExpressions;
using System.Threading.Tasks;

namespace Storytime.WindowsDriver;

/// <summary>Start is when the file's first frame was taken, in milliseconds since the Unix epoch.</summary>
internal sealed record Recording(string File, long Start);

/// <summary>Records the whole screen of the session it runs in, from the first action that asks for it.</summary>
internal sealed class ScreenRecorder(string folder) : IDisposable
{
    private ScreenRecording? _recording;

    public Recording Started()
    {
        _recording ??= ScreenRecording.Start(folder);
        return _recording.Recording;
    }

    public void Dispose()
    {
        _recording?.Dispose();
    }
}

/// <summary>ffmpeg's gdigrab recording the screen of the session it runs in to a Matroska file.</summary>
internal sealed partial class ScreenRecording : IDisposable
{
    private static readonly TimeSpan _startTimeout = TimeSpan.FromSeconds(10);
    private static readonly TimeSpan _stopTimeout = TimeSpan.FromSeconds(10);
    private const int _keptErrorLines = 20;

    private readonly Process _ffmpeg;
    private readonly Queue<string> _errorLines = new();
    private readonly TaskCompletionSource<long> _firstFrame = new(TaskCreationOptions.RunContinuationsAsynchronously);

    public Recording Recording { get; }

    private ScreenRecording(string file)
    {
        string ffmpeg = FfmpegOnPath();
        // gdigrab's input start is the wall clock of the first frame, which the output's time 0 is.
        ProcessStartInfo startInfo = new(ffmpeg, ["-hide_banner", "-f", "gdigrab", "-framerate", "30", "-i", "desktop",
            "-vf", "crop=trunc(iw/2)*2:trunc(ih/2)*2", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "20",
            "-pix_fmt", "yuv420p", "-y", file])
        {
            UseShellExecute = false,
            CreateNoWindow = true,
            // ffmpeg reads q from stdin to stop, and must not read the driver's requests or write over its replies.
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
        };
        _ffmpeg = new Process { StartInfo = startInfo };
        _ffmpeg.ErrorDataReceived += (_, line) => KeepErrorLine(line.Data);
        _ffmpeg.Start();
        _ffmpeg.BeginErrorReadLine();
        _ffmpeg.BeginOutputReadLine();
        if (!_firstFrame.Task.Wait(_startTimeout))
        {
            _ffmpeg.Kill();
            throw new TimeoutException($"ffmpeg gdigrab to {file} took no frame within {_startTimeout.TotalSeconds} s: {ErrorTail()}");
        }
        Recording = new Recording(file, _firstFrame.Task.Result);
    }

    public static ScreenRecording Start(string folder)
    {
        SessionCursor.MoveMouseToShowSuppressed();
        return new ScreenRecording(Path.Combine(folder, $"screen-{Environment.ProcessId}.mkv"));
    }

    /// <summary>The first frame's time out of an ffmpeg error line naming gdigrab's input start in seconds.</summary>
    public static long? FirstFrameMilliseconds(string errorLine)
    {
        Match match = InputStart().Match(errorLine);
        if (!match.Success)
        {
            return null;
        }
        decimal seconds = decimal.Parse(match.Groups[1].Value, CultureInfo.InvariantCulture);
        return (long)Math.Round(seconds * 1000);
    }

    private static string FfmpegOnPath()
    {
        string path = Environment.GetEnvironmentVariable("PATH") ?? "";
        foreach (string folder in path.Split(Path.PathSeparator, StringSplitOptions.RemoveEmptyEntries))
        {
            string candidate = Path.Combine(folder, "ffmpeg.exe");
            if (File.Exists(candidate))
            {
                return candidate;
            }
        }
        throw new FileNotFoundException("--video needs ffmpeg on the PATH: winget install Gyan.FFmpeg");
    }

    private void KeepErrorLine(string? line)
    {
        if (line is null)
        {
            return;
        }
        lock (_errorLines)
        {
            _errorLines.Enqueue(line);
            if (_errorLines.Count > _keptErrorLines)
            {
                _errorLines.Dequeue();
            }
        }
        long? firstFrame = FirstFrameMilliseconds(line);
        if (firstFrame is not null)
        {
            _firstFrame.TrySetResult(firstFrame.Value);
        }
    }

    private string ErrorTail()
    {
        lock (_errorLines)
        {
            return string.Join(" | ", _errorLines.ToList());
        }
    }

    /// <summary>
    /// q makes ffmpeg finish the file, which a killed ffmpeg leaves unreadable. ffmpeg has already finished it and
    /// exited 0 when its session left the console, since gdigrab then fails with "Failed to capture image (error 5)".
    /// </summary>
    public void Dispose()
    {
        if (!_ffmpeg.HasExited)
        {
            _ffmpeg.StandardInput.Write("q");
            _ffmpeg.StandardInput.Close();
        }
        if (!_ffmpeg.WaitForExit(_stopTimeout))
        {
            _ffmpeg.Kill();
            throw new TimeoutException($"ffmpeg recording {Recording.File} did not stop within {_stopTimeout.TotalSeconds} s of q: {ErrorTail()}");
        }
        if (_ffmpeg.ExitCode != 0)
        {
            throw new InvalidOperationException($"ffmpeg recording {Recording.File} exited {_ffmpeg.ExitCode}: {ErrorTail()}");
        }
        _ffmpeg.Dispose();
    }

    [GeneratedRegex(@"Duration: .*, start: (\d+\.\d+)")]
    private static partial Regex InputStart();
}
