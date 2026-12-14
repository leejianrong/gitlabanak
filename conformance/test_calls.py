"""One test per row of the call table in docs/PLAN.md, driven through python-gitlab."""
import pytest
from gitlab import exceptions


def test_open_the_project(project, pid):
    assert project.id == pid


def test_file_create_read_update_delete(project, default_branch, uid):
    path = f"conformance/{uid}.yaml"
    project.files.create({"file_path": path, "branch": default_branch, "content": "a: 1\n", "commit_message": "create"})

    f = project.files.get(file_path=path, ref=default_branch)
    assert f.decode() == b"a: 1\n"
    assert f.encoding == "base64"
    for field in ("file_name", "file_path", "size", "content_sha256", "ref", "blob_id", "commit_id", "last_commit_id"):
        assert getattr(f, field), field

    f.content = "a: 2\n"
    f.save(branch=default_branch, commit_message="update")
    assert project.files.get(file_path=path, ref=default_branch).decode() == b"a: 2\n"

    f.delete(branch=default_branch, commit_message="delete")
    with pytest.raises(exceptions.GitlabGetError) as err:
        project.files.get(file_path=path, ref=default_branch)
    assert err.value.response_code == 404


def test_branch_create_get_and_isolation(project, default_branch, uid, cleanup):
    name = f"branch-{uid}"
    path = f"conformance/{uid}.txt"
    project.files.create({"file_path": path, "branch": default_branch, "content": "base\n", "commit_message": "base"})
    cleanup.append(lambda p: p.files.delete(path, default_branch, "cleanup"))

    branch = project.branches.create({"branch": name, "ref": default_branch})
    cleanup.append(lambda p: p.branches.delete(name))
    assert branch.name == name
    assert project.branches.get(name).name == name

    # a new branch starts as a copy, and a commit on it does not reach the default branch
    assert project.files.get(file_path=path, ref=name).decode() == b"base\n"
    project.files.create({"file_path": f"conformance/{uid}-only.txt", "branch": name, "content": "x", "commit_message": "on branch"})
    with pytest.raises(exceptions.GitlabGetError):
        project.files.get(file_path=f"conformance/{uid}-only.txt", ref=default_branch)

    with pytest.raises(exceptions.GitlabCreateError) as err:
        project.branches.create({"branch": name, "ref": default_branch})
    assert "already exists" in err.value.error_message


def test_commits_tree_and_raw(project, default_branch, uid, cleanup):
    path = f"conformance/{uid}-read.txt"
    project.files.create({"file_path": path, "branch": default_branch, "content": "raw bytes\n", "commit_message": f"read {uid}"})
    cleanup.append(lambda p: p.files.delete(path, default_branch, "cleanup"))

    newest = project.commits.list(ref_name=default_branch, per_page=1, get_all=False)[0]
    assert newest.title == f"read {uid}"
    assert len(newest.id) == 40 and newest.short_id and newest.parent_ids
    assert project.commits.get(newest.id).id == newest.id
    with pytest.raises(exceptions.GitlabGetError) as err:
        project.commits.get("0" * 40)
    assert err.value.response_code == 404

    names = [e["path"] for e in project.repository_tree(path="conformance", ref=default_branch, get_all=True)]
    assert path in names
    assert project.files.raw(file_path=path, ref=default_branch) == b"raw bytes\n"


def test_ci_lint(project):
    ok = project.ci_lint.create({"content": "build:\n  script: [echo hi]\n"})
    assert ok.valid and not ok.errors

    bad = project.ci_lint.create({"content": "build:\n  stage: nope\n  script: [echo hi]\n"})
    assert not bad.valid
    assert any("stage" in e for e in bad.errors)


def test_pipelines_and_jobs(project, default_branch, uid, cleanup):
    ci = "stages: [build, test]\ncompile:\n  stage: build\n  script: [echo build]\nunit:\n  stage: test\n  needs: [compile]\n  script: [echo test]\n"
    project.files.create({"file_path": ".gitlab-ci.yml", "branch": default_branch, "content": ci, "commit_message": f"ci {uid}"})
    cleanup.append(lambda p: p.files.delete(".gitlab-ci.yml", default_branch, "cleanup"))
    sha = project.commits.list(ref_name=default_branch, per_page=1, get_all=False)[0].id

    pipeline = next(p for p in project.pipelines.list(ref=default_branch, get_all=True) if p.sha == sha)
    assert pipeline.status in ("created", "pending", "running")
    assert project.pipelines.get(pipeline.id).sha == sha

    jobs = pipeline.jobs.list(get_all=True)
    assert [(j.stage, j.name) for j in jobs] == [("test", "unit"), ("build", "compile")]

    created = project.pipelines.create({"ref": default_branch})
    assert created.sha == sha and created.id != pipeline.id


def test_current_user_and_user_lookup(base, token):
    import gitlab

    gl = gitlab.Gitlab(base, private_token=token)
    gl.auth()
    assert gl.user.username
    assert [u.id for u in gl.users.list(username=gl.user.username)] == [gl.user.id]


def test_projects_list_and_get_by_path(base, token, project, pid):
    import gitlab

    gl = gitlab.Gitlab(base, private_token=token)
    listed = gl.projects.list(get_all=True)
    assert pid in [p.id for p in listed]
    assert gl.projects.get(project.path_with_namespace).id == pid
    found = gl.projects.list(search=project.path, get_all=True)
    assert pid in [p.id for p in found]


def test_tags_create_get_list_delete(project, default_branch, uid, cleanup):
    name = f"v-{uid}"
    tag = project.tags.create({"tag_name": name, "ref": default_branch, "message": "conformance"})
    cleanup.append(lambda p: p.tags.delete(name))
    assert tag.name == name and tag.message == "conformance"
    assert project.tags.get(name).commit["id"] == project.commits.list(ref_name=default_branch, per_page=1, get_all=False)[0].id
    assert name in [t.name for t in project.tags.list(search=name, get_all=True)]
    with pytest.raises(exceptions.GitlabCreateError) as err:
        project.tags.create({"tag_name": name, "ref": default_branch})
    assert err.value.response_code == 409
    project.tags.delete(name)
    with pytest.raises(exceptions.GitlabGetError) as err:
        project.tags.get(name)
    assert err.value.response_code == 404


def test_merge_requests_create_get_list_update(project, default_branch, uid, cleanup):
    branch = f"mr-{uid}"
    project.branches.create({"branch": branch, "ref": default_branch})
    project.files.create({"file_path": f"conformance/{uid}.txt", "branch": branch, "content": "x\n", "commit_message": f"mr {uid}"})
    mr = project.mergerequests.create({"source_branch": branch, "target_branch": default_branch, "title": f"MR {uid}"})
    cleanup.append(lambda p: p.mergerequests.get(mr.iid).save(state_event="close"))
    assert mr.state == "opened" and mr.source_branch == branch and mr.target_branch == default_branch
    assert project.mergerequests.get(mr.iid).title == f"MR {uid}"
    assert mr.iid in [m.iid for m in project.mergerequests.list(state="opened", target_branch=default_branch, get_all=True)]
    mr.title = f"Renamed {uid}"
    mr.save()
    assert project.mergerequests.get(mr.iid).title == f"Renamed {uid}"
    assert len(mr.commits()) == 1
    with pytest.raises(exceptions.GitlabCreateError) as err:
        project.mergerequests.create({"source_branch": f"nope-{uid}", "target_branch": default_branch, "title": "x"})
    assert err.value.response_code == 400


def test_merge_requests_close_reopen_and_merge(project, default_branch, uid, cleanup):
    branch = f"mrm-{uid}"
    project.branches.create({"branch": branch, "ref": default_branch})
    path = f"conformance/{uid}-merged.txt"
    project.files.create({"file_path": path, "branch": branch, "content": "x\n", "commit_message": f"mrm {uid}"})
    cleanup.append(lambda p: p.files.delete(path, default_branch, "cleanup"))
    mr = project.mergerequests.create({"source_branch": branch, "target_branch": default_branch, "title": f"MRM {uid}"})
    mr.state_event = "close"
    mr.save()
    assert project.mergerequests.get(mr.iid).state == "closed"
    mr.state_event = "reopen"
    mr.save()
    mr.merge()
    merged = project.mergerequests.get(mr.iid)
    assert merged.state == "merged" and merged.merge_commit_sha
    assert project.files.get(path, ref=default_branch).file_path == path
    with pytest.raises(exceptions.GitlabMRClosedError):
        merged.merge()


def test_pipeline_and_job_cancel_and_retry(project, default_branch, uid, cleanup):
    ci = "stages: [build, test]\ncompile:\n  stage: build\n  script: [echo build]\nunit:\n  stage: test\n  script: [echo test]\n"
    project.files.create({"file_path": ".gitlab-ci.yml", "branch": default_branch, "content": ci, "commit_message": f"ci {uid}"})
    cleanup.append(lambda p: p.files.delete(".gitlab-ci.yml", default_branch, "cleanup"))
    pipeline = project.pipelines.create({"ref": default_branch})
    pipeline.cancel()
    assert project.pipelines.get(pipeline.id).status == "canceled"
    pipeline.retry()
    jobs = {j.name: j for j in project.pipelines.get(pipeline.id).jobs.list(get_all=True)}
    assert set(jobs) == {"compile", "unit"} and all(j.status != "canceled" for j in jobs.values())
    project.jobs.get(jobs["compile"].id).cancel()
    assert project.jobs.get(jobs["compile"].id).status == "canceled"
    project.jobs.get(jobs["compile"].id).retry()
