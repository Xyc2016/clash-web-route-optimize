import unittest, tempfile, runpy, os
from unittest.mock import Mock
from pathlib import Path

class Routes(unittest.TestCase):
    def setUp(self):
        self.root=tempfile.TemporaryDirectory()
        self.addCleanup(self.root.cleanup)
        self.path=Path(self.root.name)/'profiles.yaml'
        self.path.write_text('current: test\n- uid: test\n  selected:\n  - name: GitHub\n    now: SG\n  extra: {}\n')
        self.func=runpy.run_path(os.getenv('SCRIPT', str(Path(__file__).resolve().parents[1]/'clash-web-route-optimize')))['optimize_service']
        self.m=self.func.__globals__
        self.nodes={'SG':'a','HK':'a','JP':'b','US':'b'}
        self.now='SG'
        self.proxies={x:{'type':'Trojan'} for x in self.nodes}
        self.proxies['GitHub']=dict(type='Selector',now='SG',all=list(self.nodes))
        self.puts=[]
        def put(sock,path,body):
            self.now=body['name']
            self.puts.append(self.now)
        def validate(*args):
            if self.now in self.bad: raise RuntimeError('offline')
        self.bad={'SG'}
        self.m.update(STATE=self.path.parent,controller_get=lambda *_:{'now':self.now},
                      controller_put=put,validate_route=validate,
                      light_check=validate,
                      probe_node=lambda sock,n,t,ms:self.m['Probe'](n,t,100,None))
    def run_case(self,recover=True,dry=False):
        return self.func('github',self.proxies,None,self.path,3000,6,40,dry,'proxy',recovery=self.nodes if recover else None)
    def test_cross(self):
        self.assertTrue(self.run_case())
        self.assertEqual(self.puts,['JP'])
        self.assertIn('now: JP',self.path.read_text())
    def test_restore(self):
        self.bad=set(self.nodes)
        with self.assertRaises(RuntimeError): self.run_case()
        self.assertEqual(self.now,'SG')
        self.assertIn('now: SG',self.path.read_text())
    def test_partial(self):
        self.bad.add('JP')
        self.run_case()
        self.assertEqual(self.puts,['JP','SG','US'])
    def test_recovered(self):
        self.bad.clear()
        self.assertFalse(self.run_case())
        self.assertFalse(self.puts)
    def test_hold(self):
        (self.path.parent/'github').touch()
        self.bad.clear()
        self.assertFalse(self.run_case(False))
        self.bad.add('SG')
        self.assertTrue(self.run_case())
    def test_external(self):
        self.now='US'
        with self.assertRaises(RuntimeError): self.run_case(False)
        self.assertFalse(self.puts)
    def test_dry(self):
        self.run_case(dry=True)
        self.assertFalse(self.puts)
    def test_no_nodes(self):
        self.m['probe_node']=lambda sock,n,t,ms:self.m['Probe'](n,t,None,'timeout')
        with self.assertRaises(RuntimeError): self.run_case()
        self.assertFalse(self.puts)
    def test_retry(self):
        self.m['time']=Mock()
        self.m['light_check']=Mock(side_effect=RuntimeError())
        self.m['validate_route']=Mock(return_value=None)
        self.assertFalse(self.m['unhealthy']('github','proxy'))
    def test_disk(self):
        self.m['persist_selection']=Mock(side_effect=OSError())
        with self.assertRaises(RuntimeError): self.run_case()
        self.assertEqual(self.now,'SG')

    def test_full_loss_but_live(self):
        self.bad.clear()
        self.m['probe_node']=lambda sock,n,t,ms:self.m['Probe'](n,t,100 if n=='JP' else None,None)
        self.assertFalse(self.run_case(False))
        self.assertFalse(self.puts)
    def test_mapping(self):
        cfg=self.path.parent/'clash-verge.yaml'
        cfg.write_text('proxies:\n'+''.join(f'- name: {k}\n  server: 127.0.0.{1 if v=="a" else 2}\n  port: 8443\n' for k,v in self.nodes.items())+'proxy-groups:\n')
        entrances=self.m['entrance_map'](cfg)
        self.assertEqual(len(set(entrances.values())),2)
        self.assertEqual(self.m['recovery_order'](self.nodes,'SG',entrances)[0],'JP')

    def test_stop(self):
        probe=Mock(side_effect=self.m['probe_node'])
        self.m['probe_node']=probe
        self.run_case()
        self.assertEqual(probe.call_count,2)
    def test_ranking(self):
        ts=self.m['SERVICES']['github']['targets']
        self.m['record_probes']('test',[self.m['Probe'](n,t,d,None) for n,ds in
            [('HK',[10,None]),('JP',[95,100]),('US',[85,120])] for t,d in zip(ts,ds)])
        scores=self.m['recent_scores']('test',ts)
        self.assertEqual(self.m['ranked_candidates'](['US','HK','JP'],ts,scores,'US'),['JP','US','HK'])
        self.assertFalse(self.m['recent_scores']('other',ts))
        self.m['time']=Mock()
        self.m['time'].time.return_value=__import__('time').time()+14401
        self.assertFalse(self.m['recent_scores']('test',ts))
    def test_partial_probe(self):
        self.m['probe_node']=lambda sock,n,t,ms:self.m['Probe'](n,t,None if n=='JP' and 'raw.' in t else 100,None)
        self.run_case()
        self.assertNotIn('JP',self.puts)
    def test_dry_history(self):
        self.run_case(dry=True)
        self.assertFalse((self.path.parent/'history.sqlite3').exists())

if __name__ == '__main__':
    unittest.main()
