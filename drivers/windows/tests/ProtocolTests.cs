using System;
using System.Text.Json;
using Xunit;

namespace Storytime.WindowsDriver.Tests;

public class ProtocolTests
{
    [Fact]
    public void DriverOptionsGiveThePipeAndTheVideoFolder()
    {
        DriverOptions options = DriverOptions.Parse(["--pipe", "storytime-1", "--video", @"C:\ProgramData\storytime"]);

        Assert.Equal(new DriverOptions("storytime-1", @"C:\ProgramData\storytime"), options);
    }

    [Fact]
    public void NoDriverOptionsGiveEmptyOnes()
    {
        Assert.Equal(new DriverOptions("", ""), DriverOptions.Parse([]));
    }

    [Theory]
    [InlineData("--video")]
    [InlineData("--audio", "x")]
    [InlineData("--video", "a", "--video", "b")]
    public void DriverOptionsParseRejectsMalformedArgumentsWithUsage(params string[] args)
    {
        ArgumentException error = Assert.Throws<ArgumentException>(() => DriverOptions.Parse(args));

        Assert.StartsWith("usage: driver [--pipe <name>] [--video <folder>]", error.Message);
    }

    [Fact]
    public void ReplyWithARecordingNamesItsFileAndStart()
    {
        DriverReply reply = new(4, true, "", [], "", new Recording(@"C:\out\recordings\screen-7.mkv", 1797002975329));

        Assert.Contains("""
            "video":{"file":"C:\\out\\recordings\\screen-7.mkv","start":1797002975329}
            """, Protocol.FormatLine(reply));
    }

    [Fact]
    public void ClickRequestFromStorytimeGivesItsControl()
    {
        string line = """{"id":3,"action":"click","args":{"window":"Ziti Desktop Edge","id":"SaveConfigButton","name":""}}""";

        DriverRequest request = Protocol.ParseLine<DriverRequest>(line);
        Control control = Protocol.Arguments<Control>(request);

        Assert.Equal(3, request.Id);
        Assert.Equal("click", request.Action);
        Assert.Equal(new Control("Ziti Desktop Edge", "SaveConfigButton", ""), control);
    }

    [Fact]
    public void ShotRequestWithNullCropGivesNoCrop()
    {
        string line = """{"id":1,"action":"shot","args":{"window":"Notepad","crop":null,"mark":null,"height":"","rest":null,"path":"out/step-01.png"}}""";

        WindowShot shot = Protocol.Arguments<WindowShot>(Protocol.ParseLine<DriverRequest>(line));

        Assert.Equal(new WindowShot("Notepad", null, null, "", null, "out/step-01.png"), shot);
    }

    [Fact]
    public void ShotRequestWithCropGivesTheCrop()
    {
        string line = """{"id":1,"action":"shot","args":{"window":"Notepad","crop":{"x":1,"y":2,"width":30,"height":40},"mark":null,"height":"","rest":null,"path":"a.png"}}""";

        WindowShot shot = Protocol.Arguments<WindowShot>(Protocol.ParseLine<DriverRequest>(line));

        Assert.Equal(new Crop(1, 2, 30, 40), shot.Crop);
    }

    [Fact]
    public void TypeRequestWithoutTextFails()
    {
        string line = """{"id":2,"action":"type","args":{"window":"Notepad","id":"","name":"Text editor"}}""";
        DriverRequest request = Protocol.ParseLine<DriverRequest>(line);

        Assert.Throws<JsonException>(() => Protocol.Arguments<TypedText>(request));
    }

    [Fact]
    public void ReplyLineHasTheFieldsStorytimeReads()
    {
        DriverReply reply = new(4, true, "", ["out/step-01.png"], "Apples", null);

        string line = Protocol.FormatLine(reply);

        Assert.Equal("""{"id":4,"ok":true,"error":"","files":["out/step-01.png"],"text":"Apples","video":null}""", line);
    }

    [Fact]
    public void RemoteReplyKeepsReplyAndActedThroughOverThePipe()
    {
        RemoteReply sent = new(new DriverReply(5, false, "no window", [], "", null), "Invoke pattern");

        RemoteReply received = Protocol.ParseLine<RemoteReply>(Protocol.FormatLine(sent));

        Assert.Equal(sent.Reply.Error, received.Reply.Error);
        Assert.False(received.Reply.Ok);
        Assert.Equal("Invoke pattern", received.ActedThrough);
    }

    [Fact]
    public void WithArgumentsReplacesOnlyTheArguments()
    {
        string line = """{"id":6,"action":"shot","args":{"window":"Ziti","crop":null,"mark":null,"height":"","rest":null,"path":"out/step-06.png"}}""";
        DriverRequest request = Protocol.ParseLine<DriverRequest>(line);

        DriverRequest moved = Protocol.WithArguments(request, new WindowShot("Ziti", null, null, "", null, "shared/shot-6.png"));

        Assert.Equal(6, moved.Id);
        Assert.Equal("shot", moved.Action);
        Assert.Equal("shared/shot-6.png", Protocol.Arguments<WindowShot>(moved).Path);
    }

    [Fact]
    public void TypeLogLineLeavesOutTheTypedText()
    {
        string line = """{"id":7,"action":"type","args":{"window":"Ziti Desktop Edge","id":"SetupCode","name":"","text":"907090"}}""";

        string logged = Protocol.LoggedArguments(Protocol.ParseLine<DriverRequest>(line));

        Assert.Equal("""{"window":"Ziti Desktop Edge","id":"SetupCode","name":""}""", logged);
    }
}
