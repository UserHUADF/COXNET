package workbench

import (
	"net/http"
	"strings"
	"testing"
)

func TestWorkflowCitationContract(t *testing.T) {
	sources := []reviewSource{
		{Key: "a", DOI: "10.5555/a"}, {Key: "b", DOI: "10.5555/b"},
		{Key: "c", DOI: "10.5555/c"}, {Key: "d", DOI: "10.5555/d"},
		{Key: "example", DOI: "10.5555/example"},
	}
	for _, form := range []string{"[@a; @b]", "[cite:b,c]", "\\cite{b,d}", "\\citep{a,b}", "\\citet{d}"} {
		if err := checkWorkflowCitations(form, sources, true); err != nil {
			t.Errorf("valid form %s: %v", form, err)
		}
		if err := checkWorkflowCitations(form, nil, false); err == nil {
			t.Errorf("accepted unknown key in %s", form)
		}
	}
	for _, form := range []string{"[@a; @missing]", "[cite:b,x]", "\\citet{b,x}", "[@a, @x]", "[@x, p. 1]"} {
		if err := checkWorkflowCitations(form, sources, false); err == nil {
			t.Errorf("unchecked citation %s", form)
		}
	}
	const examples = "`[@example]`\n\n~~~~txt\n[@example]\n~~~\n[cite:example]\n~~~~\n"
	if err := checkWorkflowCitations(examples, sources, true); err == nil {
		t.Fatal("code examples do not constitute a citation")
	}
	text := "甲 [@a; @b] 乙 [cite:b,c] 丙 \\cite{d} 丁 [@a]\n" + examples
	var refs strings.Builder
	appendCitedWorkflowReferences(&refs, []string{text}, sources)
	if strings.Contains(refs.String(), "example") || strings.Count(refs.String(), "DOI") != 4 {
		t.Fatalf("unexpected references: %s", refs.String())
	}
	report := proposalCheck(text+"\n## 研究方法\n"+refs.String(), "", proposalTargets{TargetSources: 4, TargetCharacters: 4}, sources)
	for _, want := range []string{"已引用的本轮文献 4 / 4", "正文字数（字母、汉字与数字）4 / 4", "第 10 行的标题"} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %s: %s", want, report)
		}
	}
}

func TestWorkflowNoFrozenSourceRejectsGeneratedAndManualCitations(t *testing.T) {
	ctx := t.Context()
	s, id := transitionFixture(t, "chinese_paper")
	model, calls := startFixtureModelServer(t, func(int, []byte) (int, string) { return http.StatusOK, "# Scope\n\nUnsupported [cite:absent,missing]" })
	h := NewHandler(s, nil, HandlerConfig{Model: model})
	path := projectsPath + "/" + id + "/workflow"
	postWorkflowFixture(t, h, path, map[string]any{"requestId": "start", "throughStep": "scope"}, http.StatusCreated)
	run := waitForSettledWorkflow(t, s, id, taskFailed)
	if calls.Load() != 1 || run.AcceptStepKey != "scope" || run.Steps[0].ArtifactID != "" ||
		!strings.Contains(run.Steps[0].Message, "来源清单之外") {
		t.Fatalf("unverified generated text became an artifact: %+v", run.Steps[0])
	}
	for _, example := range []struct {
		id, body string
		status   int
	}{
		{"invalid", "Unknown [@missing; @other]", http.StatusUnprocessableEntity},
		{"valid", "## 范围\n\n来源待补。\n\n格式示例 `[@missing]`", http.StatusOK},
	} {
		doc, err := s.saveWorkspaceDocument(ctx, id, example.id+".md", "", example.body)
		if err != nil {
			t.Fatal(err)
		}
		postWorkflowFixture(t, h, path+"/accept", map[string]any{
			"requestId": example.id, "stepKey": "scope", "runId": run.RunID, "expectedRevision": run.Revision, "sourceVersionId": doc.VersionID,
		}, example.status)
	}
	current, err := s.latestWorkflow(ctx, id)
	if err != nil || calls.Load() != 1 || current.Steps[0].ArtifactCount != 1 || current.AcceptStepKey != "outline" {
		t.Fatalf("expected one accepted artifact, no extra dispatch: %+v %v", current, err)
	}
}
