using System;
using System.IO;
using System.Threading.Tasks;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public sealed class LockedFilesTests : IDisposable
{
    private readonly string _folder = Directory.CreateTempSubdirectory("storytime-locked-").FullName;
    private readonly string _source;
    private readonly string _target;

    public LockedFilesTests()
    {
        _source = Path.Combine(_folder, "source.exe");
        _target = Path.Combine(_folder, "driver.exe");
        File.WriteAllText(_source, "new driver");
        File.WriteAllText(_target, "old driver");
    }

    public void Dispose()
    {
        Directory.Delete(_folder, true);
    }

    [Fact]
    public async Task CopiesOnceTheHolderReleasesWithinTheLimit()
    {
        FileStream holder = new(_target, FileMode.Open, FileAccess.ReadWrite, FileShare.None);
        Task copy = Task.Run(() => LockedFiles.CopyWhenUnlocked(_source, _target, ConsoleSessions.OwnSession, TimeSpan.FromSeconds(10)));
        await Task.Delay(TimeSpan.FromSeconds(1));
        bool copiedWhileHeld = copy.IsCompleted;
        holder.Dispose();
        await copy;

        Assert.False(copiedWhileHeld);
        Assert.Equal("new driver", File.ReadAllText(_target));
    }

    [Fact]
    public void CopyPastTheLimitNamesWhatHoldsTheTarget()
    {
        using FileStream holder = new(_target, FileMode.Open, FileAccess.ReadWrite, FileShare.None);

        TimeoutException error = Assert.Throws<TimeoutException>(
            () => LockedFiles.CopyWhenUnlocked(_source, _target, ConsoleSessions.OwnSession, TimeSpan.FromSeconds(1)));

        Assert.Contains(_target, error.Message);
        Assert.Contains($"process {Environment.ProcessId},", error.Message);
        Assert.Contains($"The screen showed session {ConsoleSessions.OwnSession}", error.Message);
    }
}
