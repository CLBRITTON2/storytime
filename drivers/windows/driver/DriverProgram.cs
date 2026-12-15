using System;
using System.IO;
using System.IO.Pipes;
using System.Text;
using FlaUI.UIA3;

namespace Storytime.WindowsDriver;

/// <summary>
/// Reads one JSON request per line and writes one reply per line, until its input closes. storytime starts it on
/// stdin and stdout; the copy started in another session serves the same requests on a named pipe. The one started in
/// a session that is not on the screen (over ssh, or in session 0) hands every action to a copy in the screen's session,
/// since UI Automation finds no controls outside it.
/// </summary>
internal static class DriverProgram
{
    public static void Run(string[] args)
    {
        DriverOptions options = DriverOptions.Parse(args);
        if (options.Pipe.Length > 0)
        {
            ServePipe(options);
            return;
        }
        ServeStandardStreams(options);
    }

    /// <summary>Records only while it acts itself: a driver in the screen's session records what it does there.</summary>
    private static void ServeStandardStreams(DriverOptions options)
    {
        UTF8Encoding encoding = new(false);
        using StreamReader input = new(Console.OpenStandardInput(), encoding);
        using StreamWriter output = new(Console.OpenStandardOutput(), encoding) { AutoFlush = true };
        using UIA3Automation automation = new();
        IActionPacing pacing = options.Pacing();
        ControlActions actions = new(automation, pacing);
        OpenedWindows opened = new(automation);
        RemoteDriver? remote = null;
        using ScreenRecorder? recorder = options.Recorder();
        try
        {
            for (string? line = input.ReadLine(); line is not null; line = input.ReadLine())
            {
                DriverRequest request = Protocol.ParseLine<DriverRequest>(line);
                try
                {
                    if (request.Action == "launch")
                    {
                        request = ProgramLaunches.InFolder(request, Directory.GetCurrentDirectory());
                    }
                    Captured captured;
                    bool screenNotReached = remote is null && ConsoleSessions.OwnSession != ConsoleSessions.ScreenSession;
                    if (request.Action == "console")
                    {
                        RemoteDriver? previous = remote;
                        remote = null;
                        previous?.Dispose();
                        string user = Protocol.Arguments<ConsoleUser>(request).User;
                        int previousScreenSession = ConsoleSessions.ScreenSession;
                        ConsoleSessions.MoveSessionToConsole(user);
                        if (ConsoleSessions.SessionOf(user) != ConsoleSessions.OwnSession)
                        {
                            remote = RemoteDriver.Start(user, options.VideoFolder, previousScreenSession);
                        }
                        captured = new Captured([], "", "");
                    }
                    else if (request.Action == "close_opened_windows" && screenNotReached)
                    {
                        // No action reached the screen's session yet, so this driver opened nothing there.
                        captured = new Captured([], "", "");
                    }
                    else
                    {
                        if (screenNotReached)
                        {
                            remote = RemoteDriver.StartOnScreen(options.VideoFolder);
                        }
                        if (remote is null)
                        {
                            Recording? video = recorder?.Started();
                            captured = Act(actions, opened, pacing, request) with { Video = video };
                        }
                        else
                        {
                            captured = remote.Send(request);
                        }
                    }
                    if (captured.ActedThrough.Length > 0)
                    {
                        Console.Error.WriteLine($"{request.Action} {Protocol.LoggedArguments(request)}: {captured.ActedThrough}");
                    }
                    output.WriteLine(Protocol.FormatLine(new DriverReply(request.Id, true, "", captured.Files, captured.Text, captured.Video)));
                }
                catch (Exception actionError)
                {
                    // Every error goes back to storytime as the reply's error, which names the step and the action.
                    output.WriteLine(Protocol.FormatLine(new DriverReply(request.Id, false, actionError.Message, [], "", null)));
                }
            }
        }
        finally
        {
            remote?.Dispose();
        }
    }

    private static void ServePipe(DriverOptions options)
    {
        using NamedPipeServerStream pipe = new(options.Pipe, PipeDirection.InOut);
        pipe.WaitForConnection();
        UTF8Encoding encoding = new(false);
        using StreamReader input = new(pipe, encoding);
        // Not disposed: storytime closes the pipe first, and disposing a writer on a closed pipe throws.
        StreamWriter output = new(pipe, encoding, -1, true) { AutoFlush = true };
        using UIA3Automation automation = new();
        IActionPacing pacing = options.Pacing();
        ControlActions actions = new(automation, pacing);
        OpenedWindows opened = new(automation);
        using ScreenRecorder? recorder = options.Recorder();
        for (string? line = input.ReadLine(); line is not null; line = input.ReadLine())
        {
            DriverRequest request = Protocol.ParseLine<DriverRequest>(line);
            RemoteReply reply;
            try
            {
                Recording? video = recorder?.Started();
                Captured captured = Act(actions, opened, pacing, request);
                reply = new RemoteReply(new DriverReply(request.Id, true, "", captured.Files, captured.Text, video), captured.ActedThrough);
            }
            catch (Exception actionError)
            {
                reply = new RemoteReply(new DriverReply(request.Id, false, actionError.Message, [], "", null), "");
            }
            output.WriteLine(Protocol.FormatLine(reply));
        }
    }

    private static Captured Act(ControlActions actions, OpenedWindows opened, IActionPacing pacing, DriverRequest request)
    {
        switch (request.Action)
        {
            case "click":
                return new Captured([], "", actions.Click(Protocol.Arguments<Control>(request)));
            case "type":
                return new Captured([], "", actions.Type(Protocol.Arguments<TypedText>(request)));
            case "pick":
                return new Captured([], "", actions.Pick(Protocol.Arguments<PickedItem>(request)));
            case "shot":
                WindowShot shot = Protocol.Arguments<WindowShot>(request);
                if (shot.Mark is { Count: > 0 })
                {
                    throw new NotSupportedException($"only a web shot takes mark, and the shot of window '{shot.Window}' " +
                        "is a Windows shot: take mark out of it");
                }
                if (shot.Height != "")
                {
                    throw new NotSupportedException($"only a web shot takes height, and the shot of window '{shot.Window}' " +
                        "is a Windows shot: take height out of it");
                }
                return new Captured([shot.Path], WindowShots.SaveWindowShot(shot, actions, pacing), "");
            case "launch":
                return new Captured([], "", ProgramLaunches.Start(Protocol.Arguments<FolderLaunch>(request)));
            case "window_text":
                IntPtr hwnd = TitledWindows.ShowTitled(Protocol.Arguments<WindowTextRequest>(request).Window);
                return new Captured([], actions.WindowText(hwnd), "");
            case "controls":
                return new Captured([], actions.ListControls(Protocol.Arguments<ControlFilter>(request)), "");
            case "close_opened_windows":
                return new Captured([], opened.CloseNew(), "");
            case "console":
                throw new InvalidOperationException("console is for the driver storytime started, not one in another session");
            default:
                throw new ArgumentException($"unknown action '{request.Action}'");
        }
    }
}
