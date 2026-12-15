using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Text;
using FlaUI.Core.Tools;
using Microsoft.Win32.TaskScheduler;
using ScheduledTask = Microsoft.Win32.TaskScheduler.Task;

namespace Storytime.WindowsDriver;

internal static class ConsoleSessions
{
    public static readonly TimeSpan ConsoleTimeout = TimeSpan.FromSeconds(30);
    private static readonly TimeSpan _pollInterval = TimeSpan.FromMilliseconds(250);
    private const int _taskHasNotRun = 0x41303;

    /// <summary>The driver in another user's session runs from here, and saves its shots here.</summary>
    public static readonly string SharedFolder = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "storytime");

    public static int OwnSession => Process.GetCurrentProcess().SessionId;

    /// <summary>The session on the screen, whose desktop UI Automation and window capture reach.</summary>
    public static int ScreenSession => (int)NativeMethods.WTSGetActiveConsoleSessionId();

    public static int SessionOf(string user)
    {
        return SignedInSession(user) ?? throw new InvalidOperationException($"{user} is not signed in to any Windows session");
    }

    /// <summary>A session whose user cannot be read throws only when no other session matches, since it may be user's.</summary>
    public static int? SignedInSession(string user)
    {
        if (!NativeMethods.WTSEnumerateSessions(IntPtr.Zero, 0, 1, out IntPtr sessions, out int count))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), "WTSEnumerateSessions failed");
        }
        Win32Exception? unread = null;
        try
        {
            int size = Marshal.SizeOf<NativeMethods.WtsSessionInfo>();
            for (int index = 0; index < count; index++)
            {
                NativeMethods.WtsSessionInfo session = Marshal.PtrToStructure<NativeMethods.WtsSessionInfo>(sessions + index * size);
                string sessionUser;
                try
                {
                    sessionUser = SessionUser(session.SessionId);
                }
                catch (Win32Exception readError)
                {
                    unread = readError;
                    continue;
                }
                if (string.Equals(sessionUser, user, StringComparison.OrdinalIgnoreCase))
                {
                    return session.SessionId;
                }
            }
        }
        finally
        {
            NativeMethods.WTSFreeMemory(sessions);
        }
        if (unread is not null)
        {
            throw unread;
        }
        return null;
    }

    /// <summary>Empty for a session no user signed in to, such as session 0.</summary>
    public static string SessionUser(int sessionId)
    {
        if (!NativeMethods.WTSQuerySessionInformation(IntPtr.Zero, sessionId, NativeMethods.WtsUserName, out IntPtr name, out _))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), $"WTSQuerySessionInformation failed for the user name of session {sessionId}");
        }
        string sessionUser = Marshal.PtrToStringUni(name) ?? "";
        NativeMethods.WTSFreeMemory(name);
        return sessionUser;
    }

    /// <summary>
    /// tscon needs SYSTEM to move a session it does not own, and a task is how an elevated process runs as SYSTEM. It
    /// denies a session a remote desktop client still holds (error 7045), as one is for a few seconds after its client
    /// closed, so this waits for the session to be disconnected first.
    /// </summary>
    public static void MoveSessionToConsole(string user)
    {
        int sessionId = SessionOf(user);
        if (NativeMethods.WTSGetActiveConsoleSessionId() == sessionId)
        {
            return;
        }
        bool disconnected = Retry.WhileFalse(() => ConnectState(sessionId) == NativeMethods.WtsDisconnected, ConsoleTimeout, _pollInterval).Result;
        if (!disconnected)
        {
            throw new TimeoutException($"session {sessionId} of {user} is still connected elsewhere (WTS connect state " +
                $"{ConnectState(sessionId)}) {ConsoleTimeout.TotalSeconds} s on, so tscon cannot move it to the console");
        }
        string taskName = $"storytime-tscon-{Environment.ProcessId}";
        string tscon = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.System), "tscon.exe");
        ScheduledTask task = StartOneShotTask(taskName, tscon, $"{sessionId} /dest:console", "SYSTEM", TaskLogonType.ServiceAccount);
        int exitCode = WaitTaskEnded(task, ConsoleTimeout);
        if (exitCode != 0)
        {
            throw new InvalidOperationException($"tscon {sessionId} /dest:console, run as SYSTEM, exited {exitCode}");
        }
        bool onConsole = Retry.WhileFalse(() => NativeMethods.WTSGetActiveConsoleSessionId() == sessionId, ConsoleTimeout, _pollInterval).Result;
        if (!onConsole)
        {
            throw new TimeoutException($"session {sessionId} of {user} is not on the console {ConsoleTimeout.TotalSeconds} s after tscon");
        }
    }

    private static int ConnectState(int sessionId)
    {
        if (!NativeMethods.WTSQuerySessionInformation(IntPtr.Zero, sessionId, NativeMethods.WtsConnectState, out IntPtr state, out _))
        {
            throw new Win32Exception(Marshal.GetLastWin32Error(), $"WTSQuerySessionInformation failed for the connect state of session {sessionId}");
        }
        int connectState = Marshal.ReadInt32(state);
        NativeMethods.WTSFreeMemory(state);
        return connectState;
    }

    /// <summary>A task is how an elevated process starts a program as SYSTEM, or as another user in that user's own session.</summary>
    public static ScheduledTask StartOneShotTask(string name, string program, string arguments, string user, TaskLogonType logonType)
    {
        TaskDefinition definition = TaskService.Instance.NewTask();
        definition.Actions.Add(new ExecAction(program, arguments));
        definition.Settings.DisallowStartIfOnBatteries = false;
        definition.Settings.StopIfGoingOnBatteries = false;
        definition.Settings.ExecutionTimeLimit = TimeSpan.Zero;
        if (logonType == TaskLogonType.ServiceAccount)
        {
            definition.Principal.RunLevel = TaskRunLevel.Highest;
        }
        ScheduledTask task = TaskService.Instance.RootFolder.RegisterTaskDefinition(
            name, definition, TaskCreation.CreateOrUpdate, user, null, logonType);
        task.Run();
        return task;
    }

    /// <summary>Deletes the task once it ended, and returns its exit code.</summary>
    public static int WaitTaskEnded(ScheduledTask task, TimeSpan timeout)
    {
        bool ended = Retry.WhileFalse(
            () => task.State is not (TaskState.Running or TaskState.Queued) && task.LastTaskResult != _taskHasNotRun,
            timeout, _pollInterval).Result;
        if (!ended)
        {
            throw new TimeoutException($"scheduled task '{task.Name}' still runs after {timeout.TotalSeconds} s");
        }
        int exitCode = task.LastTaskResult;
        TaskService.Instance.RootFolder.DeleteTask(task.Name);
        return exitCode;
    }
}

/// <summary>
/// The driver started in another user's session, since UI Automation and window capture reach only the session they
/// run in. Disposing it closes the pipe, which ends that driver.
/// </summary>
internal sealed class RemoteDriver : IDisposable
{
    private readonly string _user;
    private readonly ScheduledTask _task;
    private readonly NamedPipeClientStream _pipe;
    private readonly StreamReader _reader;
    private readonly StreamWriter _writer;
    private readonly string _videoFolder;
    private string _sharedVideo = "";

    private RemoteDriver(string user, ScheduledTask task, NamedPipeClientStream pipe, string videoFolder)
    {
        _user = user;
        _task = task;
        _pipe = pipe;
        _videoFolder = videoFolder;
        UTF8Encoding encoding = new(false);
        _reader = new StreamReader(pipe, encoding);
        _writer = new StreamWriter(pipe, encoding) { AutoFlush = true };
    }

    /// <summary>
    /// A videoFolder that is not empty makes the driver record the screen to the shared folder, and moves the recording
    /// there once that driver ended.
    /// </summary>
    public static RemoteDriver Start(string user, string videoFolder, int previousScreenSession)
    {
        if (!Directory.Exists(ConsoleSessions.SharedFolder))
        {
            Directory.CreateDirectory(ConsoleSessions.SharedFolder);
            // Users may write here, so the driver in another user's session can save its shots. icacls's output must not
            // reach this driver's stdout, which carries the replies.
            ProcessStartInfo grant = new("icacls", [ConsoleSessions.SharedFolder, "/grant", "*S-1-5-32-545:(OI)(CI)M"])
            {
                RedirectStandardOutput = true,
                RedirectStandardError = true,
            };
            using Process icacls = Process.Start(grant) ?? throw new InvalidOperationException("icacls did not start");
            string icaclsOutput = icacls.StandardOutput.ReadToEnd() + icacls.StandardError.ReadToEnd();
            icacls.WaitForExit();
            if (icacls.ExitCode != 0)
            {
                throw new InvalidOperationException($"icacls /grant on {ConsoleSessions.SharedFolder} exited {icacls.ExitCode}: {icaclsOutput}");
            }
        }
        string driverPath = Environment.ProcessPath ?? throw new InvalidOperationException("the driver's own path is unknown");
        string copiedDriver = Path.Combine(ConsoleSessions.SharedFolder, Path.GetFileName(driverPath));
        LockedFiles.CopyWhenUnlocked(driverPath, copiedDriver, previousScreenSession, LockedFiles.UnlockTimeout);
        string pipeName = $"storytime-{Environment.ProcessId}-{user}";
        string taskName = $"storytime-driver-{Environment.ProcessId}-{user}";
        string arguments = $"--pipe {pipeName}";
        if (videoFolder.Length > 0)
        {
            arguments += $" --video \"{ConsoleSessions.SharedFolder}\"";
        }
        ScheduledTask task = ConsoleSessions.StartOneShotTask(taskName, copiedDriver, arguments, user, TaskLogonType.InteractiveToken);
        NamedPipeClientStream pipe = new(".", pipeName, PipeDirection.InOut);
        try
        {
            pipe.Connect(ConsoleSessions.ConsoleTimeout);
        }
        catch (TimeoutException)
        {
            pipe.Dispose();
            int exitCode = ConsoleSessions.WaitTaskEnded(task, TitledWindows.FindTimeout);
            throw new TimeoutException($"the driver started in {user}'s session opened no pipe within " +
                $"{ConsoleSessions.ConsoleTimeout.TotalSeconds} s, and its task ended with {exitCode}");
        }
        return new RemoteDriver(user, task, pipe, videoFolder);
    }

    /// <summary>For a driver started outside the screen's session, which must be this user's.</summary>
    public static RemoteDriver StartOnScreen(string videoFolder)
    {
        string user = Environment.UserName;
        if (ConsoleSessions.SessionOf(user) != ConsoleSessions.ScreenSession)
        {
            throw new InvalidOperationException($"the driver runs in session {ConsoleSessions.OwnSession}, which is not on " +
                $"the screen, and the screen's session {ConsoleSessions.ScreenSession} is not {user}'s: sign {user} in on " +
                "the screen, or start with a console step");
        }
        return Start(user, videoFolder, ConsoleSessions.ScreenSession);
    }

    /// <summary>Its shot goes to the shared folder, and moves from there to the path storytime asked for.</summary>
    public Captured Send(DriverRequest request)
    {
        DriverRequest sent = request;
        string shotPath = "";
        if (request.Action == "shot")
        {
            WindowShot shot = Protocol.Arguments<WindowShot>(request);
            shotPath = shot.Path;
            sent = Protocol.WithArguments(request, shot with { Path = Path.Combine(ConsoleSessions.SharedFolder, $"shot-{request.Id}.png") });
        }
        _writer.WriteLine(Protocol.FormatLine(sent));
        string? line = _reader.ReadLine();
        if (line is null)
        {
            throw new IOException($"the driver in {_user}'s session closed its pipe");
        }
        RemoteReply remote = Protocol.ParseLine<RemoteReply>(line);
        if (!remote.Reply.Ok)
        {
            throw new RemoteActionException(remote.Reply.Error);
        }
        string actedThrough = "";
        if (remote.ActedThrough.Length > 0)
        {
            actedThrough = $"{remote.ActedThrough}, in {_user}'s session";
        }
        Recording? video = null;
        if (remote.Reply.Video is not null)
        {
            _sharedVideo = remote.Reply.Video.File;
            video = remote.Reply.Video with { File = Path.Combine(_videoFolder, Path.GetFileName(_sharedVideo)) };
        }
        if (shotPath.Length == 0)
        {
            return new Captured([], remote.Reply.Text, actedThrough) { Video = video };
        }
        File.Move(remote.Reply.Files[0], shotPath, true);
        return new Captured([shotPath], remote.Reply.Text, actedThrough) { Video = video };
    }

    /// <summary>
    /// When its user signed out, the pipe is broken already and Windows ended the driver (exit 1073807364), so only a
    /// non-zero exit while its user is signed in fails the run.
    /// </summary>
    public void Dispose()
    {
        try
        {
            _pipe.Dispose();
        }
        catch (IOException closeError)
        {
            Console.Error.WriteLine($"closing the pipe to {_user}'s driver: {closeError.Message}");
        }
        int exitCode = ConsoleSessions.WaitTaskEnded(_task, TitledWindows.FindTimeout);
        if (_sharedVideo.Length > 0)
        {
            File.Move(_sharedVideo, Path.Combine(_videoFolder, Path.GetFileName(_sharedVideo)), true);
        }
        if (exitCode != 0 && ConsoleSessions.SignedInSession(_user) is not null)
        {
            throw new InvalidOperationException($"the driver in {_user}'s session exited with {exitCode}");
        }
    }
}

internal sealed class RemoteActionException(string message) : Exception(message);
