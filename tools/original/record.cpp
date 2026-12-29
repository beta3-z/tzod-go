#include <gc/World.h>
#include <gc/Vehicle.h>
#include <gc/VehicleClasses.h>
#include <gc/SpawnPoint.h>
#include <gc/Crate.h>
#include <gc/Wall.h>
#include <gc/Macros.h>
#include <gc/ObjPtr.h>
#include <gc/Player.h>
#include <gc/TypeSystem.h>
#include <gc/VehicleState.h>
#include <gc/WeaponBase.h>
#include <ctx/AIManager.h>
#include <ctx/WorldController.h>
#include <ai/ai.h>
#include <gc/WorldCfg.h>
#include <fs/FileSystem.h>
#include <MapFile.h>
#include <cstdio>
#include <cstring>
struct FileStream : FS::Stream {
  FILE *f; FileStream(const char*n):f(fopen(n,"rb")){ if(!f) throw std::runtime_error("open"); }
  size_t Read(void*d,size_t s,size_t c) override { return fread(d,s,c,f);} 
  void Write(const void*,size_t) override {}
  void Seek(long long a,unsigned o) override { fseek(f,a,o);} 
  long long Tell() const override { return ftell(f);} };
// Random overlaps of a tank with whole and cut walls.
static void collisions(unsigned seed){
  auto rnd=[&]{ seed=seed*214013u+2531011u; return float((seed>>16)&0xffff)/65536; };
  World w(RectRB{0,0,16,16},true);
  for(int i=0;i<2000;i++){
    auto&wall=w.New<GC_Wall>(vec2d{112,112}); int corner=i%5; wall.SetCorner(w,corner);
    float cx=80+rnd()*64,cy=80+rnd()*64,a=rnd()*6.2831853f; vec2d at{},n{}; float d=0;
    bool hit=wall.IntersectWithRect(vec2d{18.75f,18.5f},vec2d{cx,cy},Vec2dDirection(a),at,n,d);
    if(!hit){ at={}; n={}; d=0; }
    printf("%d %.9g %.9g %.9g %d %.9g %.9g %.9g %.9g %.9g\n",corner,cx,cy,a,hit,at.x,at.y,n.x,n.y,d);
    wall.Kill(w);
  }
}
// A whole match on an untouched map: random drivers and maybe a bot. Prints the
// state of the random generator, so any difference in the logic is visible.
static void match(const char*map,int players,int bot,unsigned seed,int ticks){
  FileStream s(map); MapFile file(s,false); int W=0,H=0,L=0,T=0;
  file.getMapAttribute("width",W);file.getMapAttribute("height",H);file.getMapAttribute("west_bound",L);file.getMapAttribute("north_bound",T);
  World w(RectRB{L,T,L+W,T+H},true); w.Import(file); w.Seed(seed);
  AIManager ai(w); WorldController wc(w);
  auto rnd=[&]{ seed=seed*214013u+2531011u; return int((seed>>16)&0xffff); };
  std::vector<GC_Player*> p; std::vector<VehicleState> st(players); for(auto&x:st) memset(&x,0,sizeof x);
  for(int i=0;i<ticks;i++){
    if(i%7==0 && (int)p.size()<players){ auto&n=w.New<GC_Player>(); n.SetClass("default"); if(bot>0&&p.empty()) ai.AssignAI(&n,(AIDiffuculty)bot); p.push_back(&n); }
    if(i%30==0) for(auto&x:st){ float a=rnd()/65536.0f*6.2831853f; x.steering=vec2d{cosf(a),sinf(a)}; x.gas=rnd()%4==0?-1.f:1.f; x.weaponAngle=rnd()/65536.0f*6.2831853f; x.rotateWeapon=rnd()%4!=0; x.attack=rnd()%4!=0; x.pickup=rnd()%4==0; }
    for(size_t k=0;k<p.size();k++) if(auto v=p[k]->GetVehicle()) v->SetControllerState(st[k]);
    if(bot>0) wc.SendControllerStates(ai.ComputeAIState(w,1.0f/60));
    w.Step(1.0f/60);
    printf("%d %u",i+1,(unsigned)w._seed);
    for(auto q:p){ auto v=q->GetVehicle(); if(v) printf(" %.7g %.7g %.7g %s",v->GetPos().x,v->GetPos().y,v->GetHealth(),v->GetWeapon()?RTTypes::Inst().GetTypeInfo(v->GetWeapon()->GetType()).name:"-"); else printf(" 0 0 0 dead"); }
    puts("");
  }
  exit(0);
}
// A shooting range: one tank with the given weapon, a moving target, walls,
// crates and maybe a turret.
static void range(const char*kind,int boosted,unsigned seed,int ticks){
  World w(RectRB{0,0,32,32},true); w.Seed(seed);
  auto &types=RTTypes::Inst();
  auto put=[&](const char*n,float x,float y)->GC_Object&{ return types.CreateObject(w,types.GetTypeByName(n),vec2d{x,y}); };
  put("respawn_point",208,528); put("respawn_point",720,528);
  for(int i=0;i<12;i++) if(i!=5&&i!=6) put(i%2?"wall_brick":"wall_concrete",496,336+i*32);
  for(int i=0;i<4;i++) put("crate",600,400+i*70);
  for(int i=0;i<10;i++) put("wall_brick",880,368+i*32);
  if(strstr(kind,"turret_")) put(kind,480,720);
  GC_Player*p[2]; for(int i=0;i<2;i++){ p[i]=&w.New<GC_Player>(); p[i]->SetClass("default"); for(int k=0;k<7;k++){ w.Step(1.0f/60);} }
  VehicleState st[2]; memset(st,0,sizeof st); bool armed=false;
  for(int i=14;i<ticks;i++){
    if(!armed&&p[0]->GetVehicle()&&strstr(kind,"weap_")){ armed=true; auto v=p[0]->GetVehicle();
      ((GC_Pickup&)put(kind,v->GetPos().x,v->GetPos().y)).Attach(w,*v);
      if(boosted) ((GC_Pickup&)put("pu_booster",v->GetPos().x,v->GetPos().y)).Attach(w,*v); }
    st[0].attack=i%200<150; st[0].rotateWeapon=true; st[0].weaponAngle=0.25f*(float)(i/40%5)-0.5f; st[0].steering=vec2d{1,0};
    st[1].steering=(i/120)%2?vec2d{0,1}:vec2d{0,-1}; st[1].gas=(i/60)%3?0.6f:0;
    for(int k=0;k<2;k++) if(auto v=p[k]->GetVehicle()) v->SetControllerState(st[k]);
    w.Step(1.0f/60);
    printf("%d %u",i+1,(unsigned)w._seed);
    for(auto q:p){ auto v=q->GetVehicle(); if(v) printf(" %.7g %.7g %.7g %s",v->GetPos().x,v->GetPos().y,v->GetHealth(),v->GetWeapon()?types.GetTypeInfo(v->GetWeapon()->GetType()).name:"-"); else printf(" 0 0 0 dead"); }
    int walls=0; float hp=0; FOREACH(w.GetList(LIST_objects),GC_Object,o) if(auto b=dynamic_cast<GC_RigidBodyStatic*>(o)) if(!dynamic_cast<GC_Vehicle*>(o)){ walls++; hp+=b->GetHealth(); }
    printf(" %d %.7g\n",walls,hp);
  }
  exit(0);
}
int main(int argc,char**argv){
  if(argc==5&&strcmp(argv[4],"range")==0) range(argv[1],atoi(argv[2]),atoi(argv[3]),900);
  if(argc==7){ match(argv[1],atoi(argv[2]),atoi(argv[3]),atoi(argv[4]),atoi(argv[5])); }
  if(argc==2){ collisions(atoi(argv[1])); return 0; }
  const char*map=argv[1]; int tanks=atoi(argv[2]); unsigned seed=atoi(argv[3]); int ticks=atoi(argv[4]); const char*cls=argv[5];
  FileStream s(map); MapFile file(s,false); int W=0,H=0,L=0,T=0;
  file.getMapAttribute("width",W);file.getMapAttribute("height",H);file.getMapAttribute("west_bound",L);file.getMapAttribute("north_bound",T);
  World w(RectRB{L,T,L+W,T+H},true); w.Import(file);
  std::vector<ObjPtr<GC_Vehicle>> v; int n=0;
  std::vector<std::pair<vec2d,vec2d>> sp;
  FOREACH(w.GetList(LIST_respawns),GC_SpawnPoint,o){ if(n++<tanks) sp.push_back({o->GetPos(),o->GetDirection()}); }
  for(auto&p:sp){ auto&t=w.New<GC_Tank_Light>(p.first); t.SetClass(*GetVehicleClass(cls)); t.SetDirection(p.second); v.emplace_back(&t);} 
  std::vector<VehicleState> st(v.size()); for(auto&x:st) memset(&x,0,sizeof x);
  auto rnd=[&]{ seed=seed*214013u+2531011u; return int((seed>>16)&0xffff); };
  for(int i=0;i<ticks;i++){
    if(i%30==0) for(size_t k=0;k<v.size();k++){ float a=rnd()/65536.0f*6.2831853f; st[k].steering=vec2d{cosf(a),sinf(a)}; int g=rnd()%4; st[k].gas=g==0?-1.f:1.f; }
    for(size_t k=0;k<v.size();k++) if(v[k]) v[k]->SetControllerState(st[k]);
    w.Step(1.0f/60);
    if(i%5==4) for(size_t k=0;k<v.size();k++) if(v[k]) printf("%d %zu %.9g %.9g %.9g %.9g %.9g %.9g %.9g %.9g\n",i+1,k,v[k]->GetPos().x,v[k]->GetPos().y,v[k]->GetDirection().x,v[k]->GetDirection().y,v[k]->_lv.x,v[k]->_lv.y,v[k]->_av,v[k]->GetHealth());
  }
}
