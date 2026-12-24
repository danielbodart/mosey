# Presses Cancel on the firewall dialog ("Windows Security") through UI
# Automation. Cancel does not allow the program. It finds the dialog by
# its question text, then the Cancel button in the same window.
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
$A = [System.Windows.Automation.AutomationElement]
$T = [System.Windows.Automation.TreeScope]
$W = [System.Windows.Automation.TreeWalker]::ControlViewWalker
$log = "C:\Users\dan\AppData\Local\mosey-test\s17\fwcancel.txt"
"start" | Out-File $log
foreach ($top in $A::RootElement.FindAll($T::Children, [System.Windows.Automation.Condition]::TrueCondition)) {
  "top name=[$($top.Current.Name)] class=$($top.Current.ClassName) pid=$($top.Current.ProcessId)" | Out-File $log -Append
  $q = $top.FindFirst($T::Descendants, (New-Object System.Windows.Automation.PropertyCondition($A::NameProperty, "Do you want to allow public and private networks to access this app?")))
  if ($q) {
    "  has the firewall question" | Out-File $log -Append
    $b = $top.FindFirst($T::Descendants, (New-Object System.Windows.Automation.PropertyCondition($A::NameProperty, "Cancel")))
    if ($b) {
      $b.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
      "  invoked Cancel" | Out-File $log -Append
    }
  }
}
