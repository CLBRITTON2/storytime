using System;
using System.Collections.Generic;
using System.Windows.Forms;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public class TitledWindowsTests
{
    [Fact]
    public void FindTitledListsVisibleWindowsBeforeHiddenOnes()
    {
        string titlePart = $"storytime-test-{Guid.NewGuid()}";
        using Form hidden = new() { Text = $"{titlePart} hidden", ShowInTaskbar = false };
        using Form visible = new() { Text = $"{titlePart} visible", ShowInTaskbar = false };
        using Form other = new() { Text = "storytime-test other", ShowInTaskbar = false };
        IntPtr hiddenHandle = hidden.Handle;
        visible.Show();
        other.Show();

        IReadOnlyList<IntPtr> titled = TitledWindows.FindTitled(titlePart);

        Assert.Equal([visible.Handle, hiddenHandle], titled);
    }

    [Fact]
    public void FindTitledFindsNothingForAnUnusedTitle()
    {
        IReadOnlyList<IntPtr> titled = TitledWindows.FindTitled($"storytime-test-{Guid.NewGuid()}");

        Assert.Empty(titled);
    }
}
