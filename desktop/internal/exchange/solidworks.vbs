Option Explicit
Dim sw, doc, active, src, dst, errors, warnings, ok, title
src = WScript.Arguments(0)
dst = WScript.Arguments(1)
Set sw = CreateObject("SldWorks.Application")
errors = 0
warnings = 0
If LCase(Right(src, 7)) = ".sldprt" Then
    ' swDocPART, swOpenDocOptions_Silent + swOpenDocOptions_ReadOnly
    Set doc = sw.OpenDoc6(src, 1, 3, "", errors, warnings)
Else
    ' Import as a standalone part, with 3D Interconnect disabled by the user.
    Set doc = sw.LoadFile4(src, "r", Nothing, errors)
End If
If doc Is Nothing Then
    WScript.Echo "Open error " & errors
    WScript.Quit 1
End If
title = doc.GetTitle()
ok = False
If errors = 0 And doc.GetType() = 1 Then
    Set active = sw.ActivateDoc3(title, False, 2, errors)
    If Not (active Is Nothing) Then
        If active Is doc Then
            doc.ClearSelection2 True
            ' Current version, silent. SaveAs may change the document title.
            ok = doc.Extension.SaveAs(dst, 0, 1, Nothing, errors, warnings)
        End If
    End If
End If
sw.CloseDoc doc.GetTitle()
If Not ok Or errors <> 0 Then
    WScript.Echo "Part conversion error " & errors
    WScript.Quit 2
End If
