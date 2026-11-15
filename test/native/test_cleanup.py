"""No-process tests for the declared fixture infrastructure teardown."""
import hashlib
import json
import os
import pathlib
import tempfile
import unittest
from unittest.mock import patch
import cleanup

class FixtureStopTests(unittest.TestCase):
    def setUp(self):
        self.directory=tempfile.TemporaryDirectory(prefix="gul-fixture-stop-",dir="/tmp")
        self.addCleanup(self.directory.cleanup)
        self.root=pathlib.Path(self.directory.name).resolve()
        self.home=self.root/"home"; self.home.mkdir(mode=0o700)
        self.key="a"*64
        body=b"pinned fixture image"
        digest=hashlib.sha256(body).hexdigest()
        image=self.home/"Library/Caches/Gul/runtime"/("i-"+digest[:10])/"dolgorae"
        image.parent.mkdir(parents=True);image.write_bytes(body)
        self.image=image
        self.request={"home":str(self.home),"workspace":str(self.root/"workspace"),
            "images":{"h3":{"path":"/pinned/h3","sha256":digest},"codex":{"path":"/pinned/codex"}}}
        self.packet={"environment":{}}
        owner=str(self.home/".dolgorae/profiles"/self.key)
        self.candidates=[
            {"kind":"profile_server","profile":cleanup.PROFILE,"owner_root":owner,
                "pid":900001,"process_group_id":900001,"socket":"/private/fixture.sock","run_id":None,"verdict":"owned"},
            {"kind":"profile_log_drainer","profile":cleanup.PROFILE,"owner_root":owner,
                "pid":900002,"process_group_id":900002,"socket":None,"run_id":None,"verdict":"owned"}]
        self.runs=[{"run_id":"closed-run","profile":cleanup.PROFILE,"state":"closed","writer_authority":{"state":"none"},
            "recovery":{"recorded_server_key":self.key}}]
    def observations(self,*_args,**_kwargs):
        return {"ok":True,"data":{"items":self.runs}} if _args[-1][0]=="run" else {"ok":True,"data":{"candidates":self.candidates}}
    def fake_identity(self,pid,pgid,argv):
        return {"uid":os.getuid(),"pid":pid,"pgid":pgid,"birth":"recorded birth","argv":argv}
    def run_case(self,identity=None,absent=True,clock=None,observations=None,baseline=None,direct_drainer=False):
        with patch.object(cleanup,"public",side_effect=observations or self.observations), patch.object(cleanup,"identity",side_effect=identity or self.fake_identity), patch.object(cleanup,"pid_absent",return_value=absent), patch.object(cleanup,"group_absent",return_value=absent), patch.object(cleanup.os,"kill") as kill, patch.object(cleanup.time,"sleep"), patch.object(cleanup.time,"monotonic",side_effect=clock or [0]*10):
            self.kill=kill
            return cleanup.stop_primary_fixture(self.request,self.packet,baseline or {},direct_drainer=direct_drainer)
    def test_closed_runs_allow_only_registered_server_signal_and_require_absence(self):
        result=self.run_case()
        self.kill.assert_called_once_with(900001,cleanup.signal.SIGTERM)
        self.assertFalse(result["normal_Profile_stop"])
        self.assertTrue(result["physical_absence"])
        self.assertEqual(result["absence_samples"],5)
        path=self.home/"gate-b-primary-fixture-stop.json"
        self.assertEqual(path.stat().st_mode&0o777,0o600)
        self.assertEqual(json.loads(path.read_text())["signals"][0]["pid"],900001)
    def test_mixed_closed_keys_require_a_single_proven_direct_pair(self):
        self.runs.append({"run_id":"historical-legacy","profile":cleanup.PROFILE,"state":"closed",
            "writer_authority":{"state":"none"},"recovery":{"recorded_server_key":"b"*64}})
        with self.assertRaisesRegex(ValueError,"one Primary Profile"):
            self.run_case()
        self.kill.assert_not_called()
        self.request["images"]["h3"]["path"]=str(self.image)
        result=self.run_case(direct_drainer=True)
        self.assertTrue(result["physical_absence"])
        self.assertEqual(result["profile_server_key"],self.key)
        for candidate in self.candidates:
            candidate["owner_root"]=str(self.home/".dolgorae/profiles"/("c"*64))
        with self.assertRaisesRegex(ValueError,"exactly one publicly recorded"):
            self.run_case(direct_drainer=True)
        self.kill.assert_not_called()
    def retiring_worker(self):
        self.runs[0]["run_id"]="closed-run"
        return {"kind":"worker","profile":cleanup.PROFILE,"owner_root":str(self.home/".dolgorae"),
            "run_id":"closed-run","pid":900003,"process_group_id":900003,"verdict":"owned"}
    def test_retiring_worker_settles_naturally_before_revalidated_pair_stop(self):
        worker=self.retiring_worker()
        calls=[]
        inspections=0
        def observe(*args,**kwargs):
            nonlocal inspections
            calls.append(args[-1][0])
            if args[-1][0]=="run":return {"ok":True,"data":{"items":self.runs}}
            inspections+=1
            return {"ok":True,"data":{"candidates":self.candidates+([worker] if inspections==1 else [])}}
        result=self.run_case(observations=observe)
        self.assertTrue(result["physical_absence"])
        self.assertEqual(calls,["run","runtime","runtime","run"])
        self.kill.assert_called_once_with(900001,cleanup.signal.SIGTERM)
    def test_retiring_worker_timeout_never_signals(self):
        self.candidates.append(self.retiring_worker())
        with self.assertRaisesRegex(ValueError,"settlement bound"):
            self.run_case(clock=[0,16])
        self.kill.assert_not_called()
        self.assertFalse(json.loads((self.home/"gate-b-primary-fixture-stop.json").read_text())["physical_absence"])
    def test_foreign_or_preexisting_extra_worker_refuses_without_settlement(self):
        worker=self.retiring_worker()
        for field,value in (("run_id","foreign"),("profile","foreign"),("owner_root",str(self.home/".dolgorae/other"))):
            with self.subTest(field=field):
                bad=dict(worker);bad[field]=value
                self.candidates.append(bad)
                with self.assertRaisesRegex(ValueError,"exactly the private"):
                    self.run_case()
                self.kill.assert_not_called()
                self.candidates.pop()
        self.candidates.append(worker)
        with self.assertRaisesRegex(ValueError,"exactly the private"):
            self.run_case(baseline={worker["pid"]:"preexisting"})
        self.kill.assert_not_called()
    def test_open_run_or_retained_writer_blocks_every_signal(self):
        for field,value in (("state","idle"),("writer_authority",{"state":"active"})):
            with self.subTest(field=field):
                original=self.runs[0][field];self.runs[0][field]=value
                with self.assertRaisesRegex(ValueError,"closure and writer"):
                    self.run_case()
                self.kill.assert_not_called()
                self.runs[0][field]=original
    def test_changed_birth_blocks_signal(self):
        calls=0
        def changed(pid,pgid,argv):
            nonlocal calls
            calls+=1
            row=self.fake_identity(pid,pgid,argv)
            if calls==3:row["birth"]="replacement birth"
            return row
        with self.assertRaisesRegex(ValueError,"changed before"):
            self.run_case(identity=changed)
        self.kill.assert_not_called()
    def test_unrelated_or_duplicate_pair_blocks_signal(self):
        self.candidates[1]["profile"]="other"
        with self.assertRaisesRegex(ValueError,"exactly the private"):
            self.run_case()
        self.kill.assert_not_called()
        self.candidates[1]["profile"]=cleanup.PROFILE
        self.candidates[1]["pid"]=self.candidates[0]["pid"]
        with self.assertRaisesRegex(ValueError,"distinct"):
            self.run_case()
        self.kill.assert_not_called()
    def test_failed_absence_does_not_escalate_or_report_success(self):
        with self.assertRaisesRegex(ValueError,"termination bound"):
            self.run_case(absent=False,clock=[0,1,16])
        self.kill.assert_called_once_with(900001,cleanup.signal.SIGTERM)
        result=json.loads((self.home/"gate-b-primary-fixture-stop.json").read_text())
        self.assertFalse(result["physical_absence"])
    def specialist_proof(self):
        import live
        self.packet["functional_case"]="specialist-results"
        self.request["qualified_profile_server_key"]="b"*64
        root="root-run"; worker="member-run"
        self.runs[0]["run_id"]=root
        self.runs.append({"run_id":worker,"profile":live.OBSERVER_PROFILE,"state":"closed",
                          "writer_authority":{"state":"none"},"recovery":{"recorded_server_key":"b"*64}})
        member={"member_ref":"actual-member","run_ref":worker,"scope_ref":root,"scope_kind":"orchestrated_session",
                "role_ref":"observer","role_snapshot_digest":"sha256:"+"c"*64,"agent_configuration_digest":"sha256:"+"d"*64}
        proof={"schema":"gul.native-specialist-results/v1","case":"artifact","outcome":"complete",
               "scope":{"scope_kind":"orchestrated_session","scope_ref":root},"member":member,
               "release":{"schema":"dolgorae.native-specialist-response/v1","operation":"release_specialist",
                          "ok":True,"facts":{"member":{**member,"state":"released"}}}}
        path=self.home/"specialist-artifact.json";path.write_text(json.dumps(proof));path.chmod(0o600)
        return path,proof

    def test_released_specialist_is_validated_before_root_fixture_signal(self):
        self.specialist_proof()
        result=self.run_case()
        self.assertTrue(result["physical_absence"])
        self.assertEqual(result["profile_server_key"],self.key)
        self.kill.assert_called_once_with(900001,cleanup.signal.SIGTERM)

    def test_queue_cleanup_requires_its_own_complete_release_proof(self):
        path,proof=self.specialist_proof()
        self.packet["functional_case"]="specialist-queue"
        with self.assertRaises(FileNotFoundError):
            cleanup.primary_runs(self.request,self.packet,self.runs)
        queue=self.home/"specialist-queue-artifact.json"
        proof["case"]="queue-artifact"
        queue.write_text(json.dumps(proof));queue.chmod(0o600)
        self.assertEqual(cleanup.primary_runs(self.request,self.packet,self.runs),[self.runs[0]])
        proof["release"]["facts"]["member"]["state"]="idle"
        queue.write_text(json.dumps(proof))
        with self.assertRaises(ValueError):
            cleanup.primary_runs(self.request,self.packet,self.runs)

    def test_unverified_member_or_extra_run_never_gets_filtered_out(self):
        path,proof=self.specialist_proof()
        for change in ({"state":"running"},{"profile":cleanup.PROFILE},
                       {"recovery":{"recorded_server_key":"c"*64}},{"run_id":"foreign"}):
            original=dict(self.runs[1]);self.runs[1].update(change)
            with self.assertRaises(ValueError):self.run_case()
            self.kill.assert_not_called()
            self.runs[1]=original
        self.runs.append({**self.runs[1],"run_id":"extra"})
        with self.assertRaises(ValueError):self.run_case()
        self.kill.assert_not_called()
        self.runs.pop()
        proof["release"]["facts"]["member"]["state"]="idle"
        path.write_text(json.dumps(proof))
        with self.assertRaises(ValueError):self.run_case()
        self.kill.assert_not_called()

    def test_surviving_observer_infrastructure_is_not_signalled_or_ignored(self):
        self.specialist_proof()
        self.candidates.append({**self.candidates[0],"profile":"gul-native-observer",
                                "owner_root":str(self.home/".dolgorae/profiles"/("b"*64)),
                                "pid":900003,"process_group_id":900003})
        with self.assertRaises(ValueError):self.run_case()
        self.kill.assert_not_called()

    def test_uncertain_fixture_census_never_signals_or_claims_absence(self):
        original=list(self.candidates)
        for verdict in ("orphan","unverifiable","unknown","unexpected"):
            candidate={"kind":"worker","profile":cleanup.PROFILE,
                       "owner_root":str(self.home/".dolgorae"),"pid":900003,
                       "process_group_id":900003,"run_id":"closed-run","verdict":verdict}
            for candidates in (original+[candidate],[candidate]):
                with self.subTest(verdict=verdict,pair_present=len(candidates)>1):
                    self.candidates=candidates
                    with self.assertRaisesRegex(ValueError,"orphan or unverifiable"):
                        self.run_case()
                    self.kill.assert_not_called()
                    receipt=json.loads((self.home/"gate-b-primary-fixture-stop.json").read_text())
                    self.assertFalse(receipt["physical_absence"])
        self.candidates=original

    def test_explicitly_absent_registration_does_not_block_verified_pair(self):
        self.candidates.append({"kind":"worker","profile":cleanup.PROFILE,
                                "owner_root":str(self.home/".dolgorae"),"pid":900003,
                                "process_group_id":900003,"run_id":"closed-run","verdict":"absent"})
        result=self.run_case()
        self.assertTrue(result["physical_absence"])
        self.kill.assert_called_once_with(900001,cleanup.signal.SIGTERM)

    def test_kernel_identity_rejects_foreign_owner_or_argv(self):
        row=f"{os.getuid()} 99 99 Mon Nov 9 01:00:00 2026 /pinned/codex --fixed"
        response=type("Response",(),{"stdout":row})()
        with patch.object(cleanup.subprocess,"run",return_value=response):
            self.assertIsNotNone(cleanup.identity(99,99,["/pinned/codex","--fixed"]))
            with self.assertRaisesRegex(ValueError,"identity"):
                cleanup.identity(99,99,["/pinned/codex","--other"])

if __name__=="__main__":
    unittest.main()
