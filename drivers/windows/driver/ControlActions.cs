using System;
using System.Collections.Generic;
using System.Drawing;
using System.Linq;
using FlaUI.Core;
using FlaUI.Core.AutomationElements;
using FlaUI.Core.Conditions;
using FlaUI.Core.Definitions;
using FlaUI.Core.Input;
using FlaUI.Core.Patterns;
using FlaUI.Core.Tools;
using FlaUI.Core.WindowsAPI;
using FlaUI.UIA3;

namespace Storytime.WindowsDriver;

/// <summary>
/// Acts through a control's UI Automation pattern, which needs no foreground and no idle app. Only a control with no
/// such pattern gets the real mouse and keyboard. Each returns what it acted through, for the run log.
/// </summary>
internal sealed class ControlActions(UIA3Automation automation, IActionPacing pacing)
{
    private static readonly TimeSpan _pollInterval = TimeSpan.FromMilliseconds(250);
    private static readonly TimeSpan _itemTimeout = TimeSpan.FromSeconds(2);
    private static readonly TimeSpan _responsiveTimeout = TimeSpan.FromSeconds(10);

    public string Click(Control control)
    {
        (IntPtr hwnd, AutomationElement element, string described) = FindControl(control.Window, control.Id, control.Name);
        // A WPF Hyperlink runs its Click inside Invoke. When that Click opens a modal window (Ziti Desktop Edge's Add by
        // JWT opens a file dialog), Invoke and every later UI Automation call to the app time out until it closes.
        bool wpfHyperlink = element.ControlType == ControlType.Hyperlink && element.FrameworkType == FrameworkType.Wpf;
        if (!wpfHyperlink && element.Patterns.Invoke.TryGetPattern(out IInvokePattern? invoke))
        {
            pacing.MoveCursorTo(element);
            invoke.Invoke();
            Wait.UntilResponsive(hwnd, _responsiveTimeout);
            return "Invoke pattern";
        }
        string whyMouse = "has no Invoke pattern";
        if (wpfHyperlink)
        {
            whyMouse = "is a WPF hyperlink, whose Invoke blocks while a window its click opens is open";
        }
        ClickWithMouse(hwnd, element, control.Window, described, whyMouse);
        return $"real mouse, the control {whyMouse}";
    }

    public string Type(TypedText typed)
    {
        (IntPtr hwnd, AutomationElement found, string described) = FindControl(typed.Window, typed.Id, typed.Name);
        // The file dialog's File name box is a combo box and its edit, both with AutomationId 1148, and the dialog
        // reads only the edit.
        AutomationElement element = found;
        if (found.ControlType == ControlType.ComboBox)
        {
            element = found.FindFirstChild(condition => condition.ByControlType(ControlType.Edit)) ?? found;
        }
        // A Win32 edit's Value pattern comes from UI Automation's proxy, which sets the text with WM_SETTEXT. The file
        // dialog behind Save as does not see that text, and saves under the name it suggested.
        bool win32Edit = element.ControlType == ControlType.Edit && element.FrameworkType == FrameworkType.Win32;
        if (!win32Edit && element.Patterns.Value.TryGetPattern(out IValuePattern? value) && !value.IsReadOnly.ValueOrDefault)
        {
            pacing.MoveCursorTo(element);
            pacing.SetValue(value, typed.Text);
            Wait.UntilResponsive(hwnd, _responsiveTimeout);
            return "Value pattern";
        }
        string missing = "has no Value pattern";
        if (win32Edit)
        {
            missing = "is a Win32 edit, whose Value pattern the app does not see";
        }
        try
        {
            ClickWithMouse(hwnd, element, typed.Window, described, missing);
            // The keys go to whichever control has the focus: a file dialog's File name box once lost them to its file list.
            element.Focus();
            if (!Retry.WhileFalse(() => element.Properties.HasKeyboardFocus.ValueOrDefault, _responsiveTimeout, _pollInterval).Result)
            {
                throw new InvalidOperationException($"it did not take the keyboard focus within {_responsiveTimeout.TotalSeconds} s");
            }
            Keyboard.TypeSimultaneously(VirtualKeyShort.CONTROL, VirtualKeyShort.KEY_A);
            Keyboard.Type(VirtualKeyShort.BACK);
            foreach (char character in typed.Text)
            {
                if (character == '\r')
                {
                    continue;
                }
                if (character == '\n')
                {
                    Keyboard.Type(VirtualKeyShort.RETURN);
                }
                else
                {
                    Keyboard.Type(character);
                }
                pacing.PauseAfterKey();
            }
            Wait.UntilResponsive(hwnd, _responsiveTimeout);
        }
        catch (Exception typeError) when (typeError is not MissingPatternException)
        {
            throw new MissingPatternException($"{described} in window '{typed.Window}' {missing}, and typing with the " +
                $"real keyboard failed: {typeError.Message}", typeError);
        }
        return $"real keyboard, the control {missing}";
    }

    /// <summary>A combo box bound to a list has its items in the UI Automation tree only while it is open.</summary>
    public string Pick(PickedItem picked)
    {
        IntPtr hwnd = TitledWindows.ShowTitled(picked.Window);
        AutomationElement root = automation.FromHandle(hwnd);
        IReadOnlyList<AutomationElement> combos;
        if (picked.Id.Length > 0 || picked.Name.Length > 0)
        {
            combos = [FindControl(picked.Window, picked.Id, picked.Name).Element];
        }
        else
        {
            // Only enabled combo boxes: expanding a disabled one throws.
            ConditionBase comboCondition = automation.ConditionFactory.ByControlType(ControlType.ComboBox);
            combos = FindEnabledOnScreen(root, comboCondition, picked.Window, "combo box");
        }
        foreach (AutomationElement combo in combos)
        {
            string? actedThrough = PickInCombo(hwnd, combo, picked);
            if (actedThrough is not null)
            {
                return actedThrough;
            }
        }
        throw new InvalidOperationException($"no combo box '{picked.Id}{picked.Name}' in window '{picked.Window}' lists '{picked.Item}'");
    }

    /// <summary>The text of the window's controls that are on screen, which a step's expect is checked against.</summary>
    public string WindowText(IntPtr hwnd)
    {
        AutomationElement root = automation.FromHandle(hwnd);
        List<string> texts = [root.Properties.Name.ValueOrDefault ?? ""];
        foreach (AutomationElement element in root.FindAllDescendants())
        {
            if (element.Properties.IsOffscreen.ValueOrDefault)
            {
                continue;
            }
            string? name = element.Properties.Name.ValueOrDefault;
            if (!string.IsNullOrEmpty(name))
            {
                texts.Add(name);
            }
            if (element.Patterns.Value.TryGetPattern(out IValuePattern? value))
            {
                texts.Add(value.Value.ValueOrDefault ?? "");
            }
            if (element.Patterns.Text.TryGetPattern(out ITextPattern? text))
            {
                texts.Add(text.DocumentRange.GetText(-1));
            }
        }
        return string.Join("\n", texts);
    }

    /// <summary>A filter needs a Name or a Kind, since a whole window can list thousands of controls.</summary>
    public string ListControls(ControlFilter filter)
    {
        if (filter.Name.Length == 0 && filter.Kind.Length == 0)
        {
            throw new ArgumentException($"listing the controls of window '{filter.Window}' needs a name or a kind to filter by");
        }
        IntPtr hwnd = TitledWindows.ShowTitled(filter.Window);
        List<string> lines = [];
        foreach (AutomationElement element in automation.FromHandle(hwnd).FindAllDescendants())
        {
            if (element.Properties.IsOffscreen.ValueOrDefault)
            {
                continue;
            }
            string kind = element.Properties.ControlType.ValueOrDefault.ToString();
            string name = element.Properties.Name.ValueOrDefault ?? "";
            bool kindMatches = filter.Kind.Length == 0 || string.Equals(kind, filter.Kind, StringComparison.OrdinalIgnoreCase);
            bool nameMatches = filter.Name.Length == 0 || name.Contains(filter.Name, StringComparison.OrdinalIgnoreCase);
            if (kindMatches && nameMatches)
            {
                lines.Add($"{kind} id=\"{element.Properties.AutomationId.ValueOrDefault ?? ""}\" name=\"{name}\"");
            }
        }
        if (lines.Count == 0)
        {
            throw new InvalidOperationException($"window '{filter.Window}' has no control on screen of kind '{filter.Kind}' " +
                $"whose name holds '{filter.Name}'");
        }
        return string.Join("\n", lines);
    }

    private string? PickInCombo(IntPtr hwnd, AutomationElement combo, PickedItem picked)
    {
        string expandedThrough;
        bool hasExpander = combo.Patterns.ExpandCollapse.TryGetPattern(out IExpandCollapsePattern? expander);
        if (hasExpander)
        {
            pacing.MoveCursorTo(combo);
            expander!.Expand();
            expandedThrough = "ExpandCollapse pattern";
        }
        else
        {
            ClickWithMouse(hwnd, combo, picked.Window, $"combo box '{combo.Name}'", "has no ExpandCollapse pattern");
            expandedThrough = "real mouse, no ExpandCollapse pattern";
        }
        ConditionBase itemCondition = automation.ConditionFactory.ByName(picked.Item);
        AutomationElement? item = Retry.WhileNull(() => combo.FindFirstDescendant(itemCondition), _itemTimeout, _pollInterval).Result;
        if (item is null)
        {
            CloseCombo(hwnd, combo, expander, picked.Window);
            return null;
        }
        pacing.WaitUntilDropDownOpen(combo, item);
        string selectedThrough;
        if (item.Patterns.SelectionItem.TryGetPattern(out ISelectionItemPattern? selection))
        {
            pacing.MoveCursorTo(item);
            selection.Select();
            CloseCombo(hwnd, combo, expander, picked.Window);
            selectedThrough = "SelectionItem pattern";
        }
        else
        {
            ClickWithMouse(hwnd, item, picked.Window, $"item '{picked.Item}'", "has no SelectionItem pattern");
            selectedThrough = "real mouse, no SelectionItem pattern";
        }
        Wait.UntilResponsive(hwnd, _responsiveTimeout);
        return $"{expandedThrough}, {selectedThrough}";
    }

    private void CloseCombo(IntPtr hwnd, AutomationElement combo, IExpandCollapsePattern? expander, string window)
    {
        if (expander is not null)
        {
            expander.Collapse();
            return;
        }
        ClickWithMouse(hwnd, combo, window, $"combo box '{combo.Name}'", "has no ExpandCollapse pattern");
    }

    private (IntPtr Hwnd, AutomationElement Element, string Described) FindControl(string window, string id, string name)
    {
        IntPtr hwnd = TitledWindows.ShowTitled(window);
        AutomationElement root = automation.FromHandle(hwnd);
        ConditionBase condition;
        string described;
        if (id.Length > 0)
        {
            condition = automation.ConditionFactory.ByAutomationId(id);
            described = $"control with AutomationId '{id}'";
        }
        else
        {
            condition = automation.ConditionFactory.ByName(name);
            described = $"control with Name '{name}'";
        }
        return (hwnd, FindEnabledOnScreen(root, condition, window, described)[0], described);
    }

    /// <summary>
    /// A control that is not enabled yet ignores the action, and an offscreen one is not what a person would see.
    /// </summary>
    private static AutomationElement[] FindEnabledOnScreen(AutomationElement root, ConditionBase condition, string window, string described)
    {
        RetryResult<AutomationElement[]> enabledOnScreen = Retry.WhileEmpty(
            () => root.FindAllDescendants(condition)
                .Where(element => !element.Properties.IsOffscreen.ValueOrDefault && element.Properties.IsEnabled.ValueOrDefault)
                .ToArray(),
            TitledWindows.FindTimeout, _pollInterval, ignoreException: true);
        if (enabledOnScreen.Result is null || enabledOnScreen.Result.Length == 0)
        {
            string message = $"no enabled {described} on screen in window '{window}' within {TitledWindows.FindTimeout.TotalSeconds} s";
            if (enabledOnScreen.LastException is null)
            {
                throw new TimeoutException(message);
            }
            throw new TimeoutException($"{message}, the last search failed: {enabledOnScreen.LastException.Message}", enabledOnScreen.LastException);
        }
        return enabledOnScreen.Result;
    }

    /// <summary>
    /// The cursor stays on the control until the next shot moves it: moved away right after the click, a WPF hyperlink
    /// in an inactive window sometimes did not run its click.
    /// </summary>
    private void ClickWithMouse(IntPtr hwnd, AutomationElement element, string window, string described, string whyMouse)
    {
        try
        {
            TitledWindows.BringToForeground(hwnd, window);
            pacing.MoveCursorTo(element);
            Mouse.Click(CenterOf(element.BoundingRectangle));
            Wait.UntilResponsive(hwnd, _responsiveTimeout);
        }
        catch (Exception clickError)
        {
            throw new MissingPatternException($"{described} in window '{window}' {whyMouse}, and the real mouse click " +
                $"failed: {clickError.Message}", clickError);
        }
    }

    internal static Point CenterOf(Rectangle bounds)
    {
        return new Point(bounds.X + bounds.Width / 2, bounds.Y + bounds.Height / 2);
    }
}

internal sealed class MissingPatternException(string message, Exception inner) : Exception(message, inner);
