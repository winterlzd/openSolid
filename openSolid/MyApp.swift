import SwiftUI

@main struct MyApp: App {
    var body: some Scene {
        WindowGroup {
            ContentView()
        }
        .defaultSize(width: 1440, height: 900)
        .commands {
            CADCommands()
        }
    }
}

struct CADMenuActions {
    var newDocument: () -> Void
    var openDocument: () -> Void
    var importModel: () -> Void
    var exportModel: (CADExportFormat) -> Void
    var saveDocument: () -> Void
    var saveDocumentAs: () -> Void
    var undo: () -> Void
    var redo: () -> Void
    var deleteSelection: () -> Void
    var startSketch: () -> Void
    var startHoleWizard: () -> Void
    var finishSketch: () -> Void
    var extrude: () -> Void
    var revolve: () -> Void
    var cutExtrude: () -> Void
    var cutRevolve: () -> Void
    var linearPattern: () -> Void
    var zoomToFit: () -> Void
    var resetView: () -> Void
    var toggleMotionStudy: () -> Void
    var toggleOrigin: () -> Void
    var canUndo: Bool
    var canRedo: Bool
    var canDeleteSelection: Bool
    var canStartSketch: Bool
    var canStartHoleWizard: Bool
    var canFinishSketch: Bool
    var canExtrude: Bool
    var canRevolve: Bool
    var canCutExtrude: Bool
    var canCutRevolve: Bool
    var canLinearPattern: Bool
    var isMotionStudyOpen: Bool
}

private struct CADMenuActionsKey: FocusedValueKey {
    typealias Value = CADMenuActions
}

extension FocusedValues {
    var openSolidMenuActions: CADMenuActions? {
        get { self[CADMenuActionsKey.self] }
        set { self[CADMenuActionsKey.self] = newValue }
    }
}

private struct CADCommands: Commands {
    @FocusedValue(\.openSolidMenuActions) private var actions

    var body: some Commands {
        CommandGroup(replacing: .newItem) {
            Button("新建零件") { actions?.newDocument() }
                .keyboardShortcut("n", modifiers: .command)
        }
        CommandGroup(after: .newItem) {
            Button("打开…") { actions?.openDocument() }
                .keyboardShortcut("o", modifiers: .command)
            Button("保存") { actions?.saveDocument() }
                .keyboardShortcut("s", modifiers: .command)
            Button("另存为…") { actions?.saveDocumentAs() }
                .keyboardShortcut("s", modifiers: [.command, .shift])
            Divider()
            Button("导入…") { actions?.importModel() }
                .keyboardShortcut("i", modifiers: .command)
            Menu("导出") {
                ForEach(CADExportFormat.allCases) { format in
                    Button(format.menuTitle) { actions?.exportModel(format) }
                }
            }
        }
        CommandGroup(replacing: .undoRedo) {
            Button("撤销") { actions?.undo() }
                .keyboardShortcut("z", modifiers: .command)
                .disabled(!(actions?.canUndo ?? false))
            Button("重做") { actions?.redo() }
                .keyboardShortcut("z", modifiers: [.command, .shift])
                .disabled(!(actions?.canRedo ?? false))
            Divider()
            Button("删除所选草图实体") { actions?.deleteSelection() }
                .keyboardShortcut(.delete)
                .disabled(!(actions?.canDeleteSelection ?? false))
        }
        CommandMenu("插入") {
            Button("草图") { actions?.startSketch() }
                .keyboardShortcut("k", modifiers: [.command, .shift])
                .disabled(!(actions?.canStartSketch ?? false))
            Button("完成草图") { actions?.finishSketch() }
                .disabled(!(actions?.canFinishSketch ?? false))
            Divider()
            Button("孔向导") { actions?.startHoleWizard() }
                .disabled(!(actions?.canStartHoleWizard ?? false))
            Divider()
            Button("拉伸凸台") { actions?.extrude() }
                .disabled(!(actions?.canExtrude ?? false))
            Button("旋转凸台") { actions?.revolve() }
                .disabled(!(actions?.canRevolve ?? false))
            Button("拉伸切除") { actions?.cutExtrude() }
                .disabled(!(actions?.canCutExtrude ?? false))
            Button("旋转切除") { actions?.cutRevolve() }
                .disabled(!(actions?.canCutRevolve ?? false))
            Button("线性阵列") { actions?.linearPattern() }
                .disabled(!(actions?.canLinearPattern ?? false))
        }
        CommandMenu("视图") {
            Button("缩放至适合") { actions?.zoomToFit() }
                .keyboardShortcut("f", modifiers: [.command, .shift])
            Button("等轴测") { actions?.resetView() }
            Button("显示／隐藏原点") { actions?.toggleOrigin() }
        }
        CommandMenu("工具") {
            Button(actions?.isMotionStudyOpen == true ? "关闭运动研究" : "运动研究") {
                actions?.toggleMotionStudy()
            }
        }
    }
}
