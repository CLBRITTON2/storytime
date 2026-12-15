using System;
using System.Collections.Generic;
using System.Text.Json;

namespace Storytime.WindowsDriver;

internal sealed record DriverRequest(int Id, string Action, JsonElement Args);

/// <summary>Video is the recording that shows the action, set by a driver started with --video.</summary>
internal sealed record DriverReply(int Id, bool Ok, string Error, IReadOnlyList<string> Files, string Text, Recording? Video);

/// <summary>Id and Name come as empty strings when the story leaves them out.</summary>
internal sealed record Control(string Window, string Id, string Name);

internal sealed record TypedText(string Window, string Id, string Name, string Text);

internal sealed record PickedItem(string Window, string Id, string Name, string Item);

internal sealed record Crop(int X, int Y, int Width, int Height);

/// <summary>Height is "window" or empty, as the run story gives it.</summary>
internal sealed record WindowShot(string Window, Crop? Crop, IReadOnlyList<string>? Mark, string Height, bool? Rest, string Path);

internal sealed record ConsoleUser(string User);

internal sealed record WindowTextRequest(string Window);

/// <summary>Arguments is null when the story gives none.</summary>
internal sealed record ProgramLaunch(string Program, IReadOnlyList<string>? Arguments);

/// <summary>A launch with the folder its relative paths are in, which the driver in the screen's session needs.</summary>
internal sealed record FolderLaunch(string Program, IReadOnlyList<string> Arguments, string Folder);

/// <summary>Name is a part of a control's name and Kind its UI Automation control type. Either may be empty.</summary>
internal sealed record ControlFilter(string Window, string Name, string Kind);

internal sealed record Captured(IReadOnlyList<string> Files, string Text, string ActedThrough)
{
    public Recording? Video { get; init; }
}

/// <summary>Pipe and VideoFolder are empty when the command line leaves them out.</summary>
internal sealed record DriverOptions(string Pipe, string VideoFolder)
{
    private const string _usage = "usage: driver [--pipe <name>] [--video <folder>]";

    public static DriverOptions Parse(IReadOnlyList<string> args)
    {
        string pipe = "";
        string videoFolder = "";
        for (int index = 0; index < args.Count; index += 2)
        {
            if (index + 1 == args.Count)
            {
                throw new ArgumentException($"{_usage}, got: {string.Join(' ', args)}");
            }
            switch (args[index])
            {
                case "--pipe" when pipe.Length == 0:
                    pipe = args[index + 1];
                    break;
                case "--video" when videoFolder.Length == 0:
                    videoFolder = args[index + 1];
                    break;
                default:
                    throw new ArgumentException($"{_usage}, got: {string.Join(' ', args)}");
            }
        }
        return new DriverOptions(pipe, videoFolder);
    }

    public ScreenRecorder? Recorder()
    {
        if (VideoFolder.Length == 0)
        {
            return null;
        }
        return new ScreenRecorder(VideoFolder);
    }

    /// <summary>A recording shows each action as a person would do it, so a viewer can follow it.</summary>
    public IActionPacing Pacing()
    {
        if (VideoFolder.Length == 0)
        {
            return new InstantPacing();
        }
        return new RecordedPacing();
    }
}

/// <summary>What the driver in another session sends back over the pipe: the reply, and how it acted.</summary>
internal sealed record RemoteReply(DriverReply Reply, string ActedThrough);

internal static class Protocol
{
    private static readonly JsonSerializerOptions _options = new()
    {
        PropertyNamingPolicy = JsonNamingPolicy.CamelCase,
        PropertyNameCaseInsensitive = true,
        RespectNullableAnnotations = true,
        RespectRequiredConstructorParameters = true,
    };

    public static T ParseLine<T>(string line)
    {
        T? parsed = JsonSerializer.Deserialize<T>(line, _options);
        if (parsed is null)
        {
            throw new JsonException($"line {line} is null");
        }
        return parsed;
    }

    public static T Arguments<T>(DriverRequest request)
    {
        T? arguments = request.Args.Deserialize<T>(_options);
        if (arguments is null)
        {
            throw new JsonException($"{request.Action} request {request.Id} has null args");
        }
        return arguments;
    }

    public static DriverRequest WithArguments<T>(DriverRequest request, T arguments)
    {
        return request with { Args = JsonSerializer.SerializeToElement(arguments, _options) };
    }

    public static string FormatLine<T>(T value)
    {
        return JsonSerializer.Serialize(value, _options);
    }

    /// <summary>A type's text can be a password or a one-time code, so a type's log line names only the control.</summary>
    public static string LoggedArguments(DriverRequest request)
    {
        if (request.Action == "type")
        {
            TypedText typed = Arguments<TypedText>(request);
            return FormatLine(new Control(typed.Window, typed.Id, typed.Name));
        }
        return request.Args.GetRawText();
    }
}
