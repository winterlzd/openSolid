Option Explicit
' Only open the DXFs generated in this job. Sheet names are Unicode data,
' never filenames. Coordinates already include the model-to-paper scale.
Dim sw, files, manifest, base, dst, doc, count, activeName, errors, warnings, ok
Set files = CreateObject("Scripting.FileSystemObject")
base = WScript.Arguments(0)
dst = WScript.Arguments(1)
Set manifest = files.OpenTextFile(base, 1, False, -1)
count = CLng(manifest.ReadLine)
activeName = manifest.ReadLine
Set sw = CreateObject("SldWorks.Application")
Set doc = Nothing
errors = CLng(0)
warnings = CLng(0)
ok = False
On Error Resume Next
ok = ImportSheets()
If Err.Number <> 0 Then
    WScript.Echo Err.Description
    ok = False
    Err.Clear
End If
If Not (doc Is Nothing) Then sw.CloseDoc doc.GetTitle()
manifest.Close
On Error GoTo 0
If Not ok Or errors <> 0 Then
    WScript.Echo "Drawing conversion error " & errors
    WScript.Quit 2
End If

Function ImportSheets()
    Dim i, name, width, height, firstAngle, path, opts, feature, sheet
    ImportSheets = False
    For i = 0 To count - 1
        name = manifest.ReadLine
        width = CDbl(manifest.ReadLine) / 1000
        height = CDbl(manifest.ReadLine) / 1000
        firstAngle = (manifest.ReadLine = "true")
        path = base & "-" & CStr(i) & ".dxf"
        Set opts = sw.GetImportFileData(path)
        ' Omit the empty Layout1. Import only the millimetre model space.
        opts.ImportMethod("") = 0
        If i = 0 Then
            opts.ImportMethod("Model") = 1
            opts.SheetName("Model") = name
        Else
            opts.ImportMethod("Model") = 3
        End If
        opts.LengthUnit("Model") = 0
        If Not opts.SetSheetScale("Model", 1, 1) Then Exit Function
        If Not opts.SetPosition("Model", 2, 0, 0) Then Exit Function
        If Not opts.SetPaperSize("Model", 12, height, width) Then Exit Function
        If i = 0 Then
            Set doc = sw.LoadFile4(path, "", opts, errors)
            If doc Is Nothing Then Exit Function
            If errors <> 0 Or doc.GetType() <> 3 Then Exit Function
        Else
            If Not doc.NewSheet4(name, 12, 13, 1, 1, firstAngle, "", width, height, "", 0, 0, 0, 0, 0, 0) Then Exit Function
            If Not doc.ActivateSheet(name) Then Exit Function
            If Not doc.Extension.SelectByID2(name, "SHEET", 0, 0, 0, False, 0, Nothing, 0) Then Exit Function
            Set feature = doc.FeatureManager.InsertDwgOrDxfFile2(path, opts)
            If feature Is Nothing Then Exit Function
        End If
        Set sheet = doc.GetCurrentSheet()
        If sheet.GetName() <> name Then Exit Function
        doc.ClearSelection2 True
        doc.ViewZoomtofit2
    Next
    If doc.GetSheetCount() <> count Then Exit Function
    If Not doc.ActivateSheet(activeName) Then Exit Function
    doc.ForceRebuild3 False
    ImportSheets = doc.Extension.SaveAs(dst, 0, 1, Nothing, errors, warnings)
End Function
