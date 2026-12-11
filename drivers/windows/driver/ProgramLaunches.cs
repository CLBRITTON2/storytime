using System;
using System.Diagnostics;
using System.IO;

namespace Storytime.WindowsDriver;

internal static class ProgramLaunches
{
    public static DriverRequest InFolder(DriverRequest request, string folder)
    {
        ProgramLaunch launch = Protocol.Arguments<ProgramLaunch>(request);
        return Protocol.WithArguments(request, new FolderLaunch(launch.Program, launch.Arguments ?? [], folder));
    }

    /// <summary>
    /// Starts through the shell, so the program inherits none of the driver's handles: a console program would
    /// otherwise write into the replies on stdout. A bare program name is found on PATH and in App Paths.
    /// </summary>
    public static string Start(FolderLaunch launch)
    {
        string program = launch.Program;
        if (Path.GetDirectoryName(program) is { Length: > 0 } && !Path.IsPathRooted(program))
        {
            program = Path.GetFullPath(Path.Combine(launch.Folder, program));
        }
        ProcessStartInfo start = new(program, launch.Arguments)
        {
            WorkingDirectory = launch.Folder,
            UseShellExecute = true,
        };
        using Process? started = Process.Start(start);
        return $"started {program} in {launch.Folder}";
    }
}
