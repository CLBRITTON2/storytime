using System;
using System.ComponentModel;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text;
using FlaUI.Core.Tools;

namespace Storytime.WindowsDriver;

internal static class LockedFiles
{
    public static readonly TimeSpan UnlockTimeout = TimeSpan.FromSeconds(10);
    private static readonly TimeSpan _pollInterval = TimeSpan.FromMilliseconds(100);
    private const int _sharingViolation = unchecked((int)0x80070020);
    private const int _errorMoreData = 234;
    private const int _rmSessionKeyLength = 33;

    /// <summary>
    /// The driver another session ran from target can hold it for a moment after its task ended, so a sharing violation
    /// is retried until timeout.
    /// </summary>
    public static void CopyWhenUnlocked(string source, string target, int previousScreenSession, TimeSpan timeout)
    {
        bool copied = Retry.WhileFalse(() => CopiedUnlessShared(source, target), timeout, _pollInterval).Result;
        if (!copied)
        {
            throw new TimeoutException($"{target} is still in use {timeout.TotalSeconds} s, held by {Holders(target)}, " +
                $"so the driver cannot be copied over it. The screen showed {SessionWithUser(previousScreenSession)} " +
                "before this copy");
        }
    }

    private static bool CopiedUnlessShared(string source, string target)
    {
        try
        {
            File.Copy(source, target, true);
            return true;
        }
        catch (IOException copyError) when (copyError.HResult == _sharingViolation)
        {
            return false;
        }
    }

    /// <summary>A session whose user cannot be read still names its id, so the copy's timeout is the error raised.</summary>
    private static string SessionWithUser(int sessionId)
    {
        string user;
        try
        {
            user = ConsoleSessions.SessionUser(sessionId);
        }
        catch (Win32Exception readError)
        {
            return $"session {sessionId}, whose user could not be read ({readError.Message})";
        }
        if (user.Length == 0)
        {
            return $"session {sessionId}, which no user is signed in to";
        }
        return $"session {sessionId} of {user}";
    }

    private static string Holders(string path)
    {
        StringBuilder sessionKey = new(_rmSessionKeyLength);
        int startError = NativeMethods.RmStartSession(out uint session, 0, sessionKey);
        if (startError != 0)
        {
            return $"a process Restart Manager could not name (RmStartSession error {startError})";
        }
        try
        {
            int registerError = NativeMethods.RmRegisterResources(session, 1, [path], 0, IntPtr.Zero, 0, null);
            if (registerError != 0)
            {
                return $"a process Restart Manager could not name (RmRegisterResources error {registerError})";
            }
            uint count = 0;
            NativeMethods.RmProcessInfo[] processes = [];
            int listError = NativeMethods.RmGetList(session, out uint needed, ref count, null, out _);
            while (listError == _errorMoreData)
            {
                processes = new NativeMethods.RmProcessInfo[needed];
                count = needed;
                listError = NativeMethods.RmGetList(session, out needed, ref count, processes, out _);
            }
            if (listError != 0)
            {
                return $"a process Restart Manager could not name (RmGetList error {listError})";
            }
            if (count == 0)
            {
                return "no process Restart Manager could find";
            }
            IEnumerable<string> named = processes.Take((int)count).Select(
                process => $"{process.AppName} (process {process.Process.ProcessId}, session {process.TSSessionId})");
            return string.Join(", ", named);
        }
        finally
        {
            int endError = NativeMethods.RmEndSession(session);
            if (endError != 0)
            {
                Console.Error.WriteLine($"RmEndSession error {endError} after listing the holders of {path}");
            }
        }
    }
}
