# Малює растрові шрифти з Liberation Sans. Запускати з папки kindle, потрібен Pillow.
from PIL import Image,ImageDraw,ImageFont
import json
R='/usr/share/fonts/truetype/liberation/LiberationSans-%s.ttf'
full=" !%()*+,-./0123456789:;<>?ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyzАБВГҐДЕЄЖЗИІЇЙКЛМНОПРСТУФХЦЧШЩЬЮЯабвгґдеєжзиіїйклмнопрстуфхцчшщьюя'’–·«»_"
for n,st,sz,ch in (('clock','Bold',200,'0123456789:-'),('big','Bold',48,full),('mid','Regular',29,full),('txt','Regular',24,full),('txb','Bold',24,full),('sm','Regular',19,full)):
    f=ImageFont.truetype(R%st,sz);asc,desc=f.getmetrics();x=0;g={};w=sum(int(f.getlength(c))+8 for c in ch)
    im=Image.new('L',(w,asc+desc),0);d=ImageDraw.Draw(im)
    for c in ch:
        a=round(f.getlength(c));d.text((x+3,0),c,font=f,fill=255);g[c]=[x,a];x+=a+7
    im.save(f'app/font/{n}.png');json.dump({'h':asc+desc,'g':g},open(f'app/font/{n}.json','w'),ensure_ascii=False)
