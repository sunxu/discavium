package main

import (
 "bytes"
 "encoding/binary"
 "errors"
 "fmt"
 "image"
 _ "image/png"
 "io"
 "unicode/utf8"
)

// 实验仅支持原生分轨 FLAC 与标准 STREAMINFO/SEEKTABLE/COMMENT/PICTURE/PADDING。
// 保留原始压缩帧的映射，不解码、重编码或物化完整虚拟文件。
const metadataLimit = 16 << 20

type flacView struct{
 src io.ReaderAt
 header []byte
 frameOffset int64
 size int64
}

type metadataBlock struct{ kind byte; body []byte }

func appendBlock(w *bytes.Buffer, b metadataBlock, last bool) error {
 if len(b.body)>0xffffff{return errors.New("FLAC 元数据块长度溢出")}
 k:=b.kind
 if last{k|=0x80}
 n:=len(b.body)
 w.Write([]byte{k,byte(n>>16),byte(n>>8),byte(n)})
 w.Write(b.body)
 return nil
}

func newFLACView(src io.ReaderAt, length int64, title string, picture []byte)(*flacView,error){
 if length<42||!utf8.ValidString(title)||len(title)>65536||len(picture)>metadataLimit{return nil,errors.New("无效实验输入")}
 var magic [4]byte
 if _,err:=src.ReadAt(magic[:],0);err!=nil||string(magic[:])!="fLaC"{return nil,errors.New("不是原生 FLAC")}
 var blocks []metadataBlock
 var offset int64=4
 streamSeen,seekSeen:=false,false
 for {
  var hdr [4]byte
  if offset+4>length||offset+4>metadataLimit{return nil,errors.New("元数据头截断或超出实验预算")}
  if _,err:=src.ReadAt(hdr[:],offset);err!=nil{return nil,err}
  kind:=hdr[0]&0x7f
  size:=int64(hdr[1])<<16|int64(hdr[2])<<8|int64(hdr[3])
  offset+=4
  if size>length-offset||offset+size>metadataLimit{return nil,errors.New("元数据块截断或超出实验预算")}
  if !streamSeen&&kind!=0{return nil,errors.New("首块不是 STREAMINFO")}
  switch kind{
  case 0,3:
   if kind==0&&(streamSeen||size!=34){return nil,errors.New("无效 STREAMINFO")}
   if kind==3&&(seekSeen||size%18!=0){return nil,errors.New("无效 SEEKTABLE")}
   body:=make([]byte,int(size))
   if _,err:=src.ReadAt(body,offset);err!=nil{return nil,err}
   blocks=append(blocks,metadataBlock{kind,body})
   if kind==0{streamSeen=true}else{seekSeen=true}
  case 1,4,6:
   // 替换原描述标签与图片，丢弃 padding。不是通用元数据保存器。
  default:
   return nil,fmt.Errorf("实验不支持元数据类型 %d",kind)
  }
  offset+=size
  if hdr[0]&0x80!=0{break}
 }
 if offset>=length{return nil,errors.New("缺少音频帧")}
 var comment bytes.Buffer
 putLE:=func(v uint32){binary.Write(&comment,binary.LittleEndian,v)}
 vendor:="Discavium experiment"
 tag:="TITLE="+title
 putLE(uint32(len(vendor)));comment.WriteString(vendor);putLE(1);putLE(uint32(len(tag)));comment.WriteString(tag)
 blocks=append(blocks,metadataBlock{4,comment.Bytes()})

 cfg,format,err:=image.DecodeConfig(bytes.NewReader(picture))
 if err!=nil||format!="png"||cfg.Width<=0||cfg.Height<=0{return nil,errors.New("封面不是有效 PNG 头")}
 // 实验 fixture 固定为 RGB8 PNG；色深 24 不推断任意图像。
 if len(picture)<29||picture[24]!=8||picture[25]!=2{return nil,errors.New("实验仅接受 RGB8 PNG")}
 var pic bytes.Buffer
 putBE:=func(v uint32){binary.Write(&pic,binary.BigEndian,v)}
 putBE(3);putBE(uint32(len("image/png")));pic.WriteString("image/png")
 putBE(0);putBE(uint32(cfg.Width));putBE(uint32(cfg.Height));putBE(24);putBE(0)
 putBE(uint32(len(picture)));pic.Write(picture)
 blocks=append(blocks,metadataBlock{6,pic.Bytes()})
 var header bytes.Buffer
 header.WriteString("fLaC")
 for i,b:=range blocks{if err:=appendBlock(&header,b,i==len(blocks)-1);err!=nil{return nil,err}}
 if int64(header.Len())>metadataLimit{return nil,errors.New("生成元数据超过实验预算")}
 frames:=length-offset
 if frames>int64(^uint64(0)>>1)-int64(header.Len()){return nil,errors.New("虚拟文件长度溢出")}
 return &flacView{src:src,header:header.Bytes(),frameOffset:offset,size:int64(header.Len())+frames},nil
}

func(v *flacView) ReadAt(p []byte,off int64)(int,error){
 if off<0{return 0,errors.New("负偏移")}
 if len(p)==0{return 0,nil}
 if off>=v.size{return 0,io.EOF}
 want:=int(min(int64(len(p)),v.size-off))
 n:=0
 h:=int64(len(v.header))
 if off<h{
  n=copy(p[:want],v.header[off:])
  off+=int64(n)
 }
 if n<want{
  m,err:=v.src.ReadAt(p[n:want],v.frameOffset+off-h)
  n+=m
  if err!=nil||n!=want{
   if err==nil||err==io.EOF{err=io.ErrUnexpectedEOF}
   return n,err
  }
 }
 if n<len(p){return n,io.EOF}
 return n,nil
}
