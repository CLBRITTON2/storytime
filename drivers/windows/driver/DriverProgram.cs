using System;
using System.IO;
using System.IO.Pipes;
using System.Text;
using FlaUI.UIA3;

namespace Storytime.WindowsDriver;

/// <summary>
/// Reads one JSON request per line and writes one reply per line, until its input closes. storytime starts it on
/// stdin and stdout; the copy started in another user's session serves the same requests on a named pipe.
/// </summary>
internal static class DriverProgram
{
    public static void Run(string[] args)
    {
        if (args.Length == 2 && args[0] == "--pipe")
        {
            ServePipe(args[1]);
            return;
        }
        if (args.Length != 0)
        {
            throw new ArgumentException($"usage: driver [--pipe <name>], got: {string.Join(' ', args)}");
        }
        ServeStandardStreams();
    }

    private static void ServeStandardStreams()
    {
        UTF8Encoding encoding = new(false);
        using StreamReader input = new(Console.OpenStandardInput(), encoding);
        using StreamWriter output = new(Console.OpenStandardOutput(), encoding) { AutoFlush = true };
        using UIA3Automation automation = new();
        ControlActions actions = new(automation);
        RemoteDriver? remote = null;
        try
        {
            for (string? line = input.ReadLine(); line is not null; line = input.ReadLine())
            {
                DriverRequest request = Protocol.ParseLine<DriverRequest>(line);
                try
                {
                    Captured captured;
                    if (request.Action == "console")
                    {
                        remote?.Dispose();
                        remote = null;
                        string user = Protocol.Arguments<ConsoleUser>(request).User;
                        ConsoleSessions.MoveSessionToConsole(user);
                        if (!string.Equals(user, Environment.UserName, StringComparison.OrdinalIgnoreCase))
                        {
                            remote = RemoteDriver.Start(user);
                        }
                        captured = new Captured([], "", "");
                    }
                    else if (remote is not null)
                    {
                        captured = remote.Send(request);
                    }
                    else
                    {
                        captured = Act(actions, request);
                    }
                    if (captured.ActedThrough.Length > 0)
                    {
                        Console.Error.WriteLine($"{request.Action} {request.Args.GetRawText()}: {captured.ActedThrough}");
                    }
                    output.WriteLine(Protocol.FormatLine(new DriverReply(request.Id, true, "", captured.Files, captured.Text)));
                }
                catch (Exception actionError)
                {
                    // Every error goes back to storytime as the reply's error, which names the step and the action.
                    output.WriteLine(Protocol.FormatLine(new DriverReply(request.Id, false, actionError.Message, [], "")));
                }
            }
        }
        finally
        {
            remote?.Dispose();
        }
    }

    private static void ServePipe(string pipeName)
    {
        using NamedPipeServerStream pipe = new(pipeName, PipeDirection.InOut);
        pipe.WaitForConnection();
        UTF8Encoding encoding = new(false);
        using StreamReader input = new(pipe, encoding);
        using StreamWriter output = new(pipe, encoding) { AutoFlush = true };
        using UIA3Automation automation = new();
        ControlActions actions = new(automation);
        for (string? line = input.ReadLine(); line is not null; line = input.ReadLine())
        {
            DriverRequest request = Protocol.ParseLine<DriverRequest>(line);
            RemoteReply reply;
            try
            {
                Captured captured = Act(actions, request);
                reply = new RemoteReply(new DriverReply(request.Id, true, "", captured.Files, captured.Text), captured.ActedThrough);
            }
            catch (Exception actionError)
            {
                reply = new RemoteReply(new DriverReply(request.Id, false, actionError.Message, [], ""), "");
            }
            output.WriteLine(Protocol.FormatLine(reply));
        }
    }

    private static Captured Act(ControlActions actions, DriverRequest request)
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
                return new Captured([shot.Path], WindowShots.SaveWindowShot(shot, actions), "");
            case "console":
                throw new InvalidOperationException("console is for the driver storytime started, not one in another session");
            default:
                throw new ArgumentException($"unknown action '{request.Action}'");
        }
    }
}
