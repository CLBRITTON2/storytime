using System.Collections.Generic;
using System.Text.Json;

namespace Storytime.WindowsDriver;

internal sealed record DriverRequest(int Id, string Action, JsonElement Args);

internal sealed record DriverReply(int Id, bool Ok, string Error, IReadOnlyList<string> Files, string Text);

/// <summary>Id and Name come as empty strings when the story leaves them out.</summary>
internal sealed record Control(string Window, string Id, string Name);

internal sealed record TypedText(string Window, string Id, string Name, string Text);

internal sealed record PickedItem(string Window, string Id, string Name, string Item);

internal sealed record Crop(int X, int Y, int Width, int Height);

internal sealed record WindowShot(string Window, Crop? Crop, string Path);

internal sealed record ConsoleUser(string User);

internal sealed record Captured(IReadOnlyList<string> Files, string Text, string ActedThrough);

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
}
