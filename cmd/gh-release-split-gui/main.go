//go:build windows

// Command gh-release-split-gui is a Windows GUI front-end for gh-release-split:
// pick a file, a repository (or a local output folder) and the flags, then run.
package main

import (
	"fmt"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"github.com/des1roer/gh-release-split/internal/core"
)

// rsrc gives the manifest ID 1 and the icon group ID 2.
const appIconResourceID = 2

const defaultTag = "1.0.0"

func main() {
	var mw *walk.MainWindow
	var sourceEdit, repoEdit, outDirEdit, tagEdit, partSizeEdit, nameEdit *walk.LineEdit
	var replaceCheck, packCheck *walk.CheckBox
	var runButton *walk.PushButton
	var progressBar *walk.ProgressBar
	var statusLabel *walk.Label
	var logBox *walk.TextEdit

	onBrowseFile := func() {
		dlg := new(walk.FileDialog)
		dlg.Title = "Выберите файл"
		ok, err := dlg.ShowOpen(mw)
		if err != nil {
			walk.MsgBox(mw, "Ошибка", err.Error(), walk.MsgBoxIconError)
			return
		}
		if ok {
			sourceEdit.SetText(dlg.FilePath)
		}
	}

	onBrowseOutDir := func() {
		dlg := new(walk.FileDialog)
		dlg.Title = "Выберите папку"
		ok, err := dlg.ShowBrowseFolder(mw)
		if err != nil {
			walk.MsgBox(mw, "Ошибка", err.Error(), walk.MsgBoxIconError)
			return
		}
		if ok {
			outDirEdit.SetText(dlg.FilePath)
		}
	}

	onRun := func() {
		req := core.Request{
			SourcePath: sourceEdit.Text(),
			RepoSlug:   repoEdit.Text(),
			OutDir:     outDirEdit.Text(),
			Tag:        tagEdit.Text(),
			PartSize:   partSizeEdit.Text(),
			Replace:    replaceCheck.Checked(),
			Pack:       packCheck.Checked(),
			Name:       nameEdit.Text(),
		}

		runButton.SetEnabled(false)
		logBox.SetText("")
		progressBar.SetValue(0)
		statusLabel.SetText("Выполняется...")

		go func() {
			logf := func(format string, args ...any) {
				line := fmt.Sprintf(format, args...)
				mw.Synchronize(func() {
					appendLogLine(logBox, line)
				})
			}

			lastPercent := int64(-1)
			progress := func(label string, done, total int64, elapsed time.Duration) {
				percent := int64(0)
				if total > 0 {
					percent = done * 100 / total
				}
				if percent == lastPercent {
					return
				}
				lastPercent = percent
				mw.Synchronize(func() {
					progressBar.SetValue(int(percent))
					statusLabel.SetText(fmt.Sprintf("%s  %d%%  %s / %s", label, percent, core.HumanSize(done), core.HumanSize(total)))
				})
			}

			err := core.Execute(req, logf, progress)

			mw.Synchronize(func() {
				runButton.SetEnabled(true)
				if err != nil {
					statusLabel.SetText("Ошибка")
					appendLogLine(logBox, "ошибка: "+err.Error())
					walk.MsgBox(mw, "Ошибка", err.Error(), walk.MsgBoxIconError)
					return
				}
				statusLabel.SetText("Готово")
			})
		}()
	}

	err := MainWindow{
		AssignTo: &mw,
		Title:    "gh-release-split",
		Icon:     appIconResourceID,
		Size:     Size{Width: 760, Height: 480},
		MinSize:  Size{Width: 560, Height: 400},
		Layout:   VBox{},
		Children: []Widget{
			Composite{
				Layout: Grid{Columns: 3},
				Children: []Widget{
					Label{Text: "Файл для загрузки:"},
					LineEdit{AssignTo: &sourceEdit},
					PushButton{Text: "Обзор...", OnClicked: onBrowseFile},

					Label{Text: "Репозиторий (owner/repo или URL):"},
					LineEdit{AssignTo: &repoEdit, ColumnSpan: 2},

					Label{Text: "Папка для локальной нарезки (вместо загрузки):"},
					LineEdit{AssignTo: &outDirEdit},
					PushButton{Text: "Обзор...", OnClicked: onBrowseOutDir},

					Label{Text: "Тег релиза:"},
					LineEdit{AssignTo: &tagEdit, Text: defaultTag, ColumnSpan: 2},

					Label{Text: "Размер тома:"},
					LineEdit{AssignTo: &partSizeEdit, Text: core.DefaultPartSize, ColumnSpan: 2},

					Label{Text: "Имя ассета (пусто = имя файла):"},
					LineEdit{AssignTo: &nameEdit, ColumnSpan: 2},
				},
			},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					CheckBox{AssignTo: &replaceCheck, Text: "Заменить существующие файлы в релизе (-replace)"},
					CheckBox{AssignTo: &packCheck, Text: "Всегда паковать в 7z (-pack)"},
					HSpacer{},
				},
			},
			PushButton{AssignTo: &runButton, Text: "Запустить", OnClicked: onRun},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					ProgressBar{AssignTo: &progressBar, MinValue: 0, MaxValue: 100},
				},
			},
			Label{AssignTo: &statusLabel, Text: "Готово к запуску"},
			TextEdit{AssignTo: &logBox, ReadOnly: true, VScroll: true, MinSize: Size{Height: 100}},
		},
	}.Create()
	if err != nil {
		panic(err)
	}

	mw.Run()
}

func appendLogLine(logBox *walk.TextEdit, line string) {
	text := logBox.Text()
	if text != "" {
		text += "\r\n"
	}
	logBox.SetText(text + line)
	logBox.SendMessage(0x00B6 /* EM_SCROLLCARET */, 0, 0)
}
