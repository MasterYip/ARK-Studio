/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.ClipData;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Rect;
import android.net.Uri;
import android.provider.OpenableColumns;
import android.text.Editable;
import android.util.Base64;
import android.util.Pair;
import android.view.View;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import androidx.core.view.ContentInfoCompat;
import androidx.core.view.ViewCompat;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONObject;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.util.Locale;
import java.util.UUID;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** ARK project image Markdown, shared by keyboard, paste, drop and the system file picker. */
final class ProjectMessageImages {
    static final int PICK=842;
    private static final int LARGE=3*1024*1024;
    private static final Pattern PENDING=Pattern.compile("!\\[Uploading image]\\(#upload-[A-Za-z0-9-]+\\)");
    private static final Pattern IMAGE=Pattern.compile("!\\[([^]\\n]*)]\\(\\s*(media:(\\d+)|/api/(?:agent/v1/)?media/(project/)?(\\d+)/raw)\\s*\\)");
    private final AgentConversationActivity activity;
    private final EditText editor;

    ProjectMessageImages(AgentConversationActivity activity, EditText editor) {
        this.activity=activity;
        this.editor=editor;
        ViewCompat.setOnReceiveContentListener(editor,new String[]{"image/*"},(view, payload) -> {
            Pair<ContentInfoCompat,ContentInfoCompat> split=payload.partition(item -> {
                Uri uri=item.getUri();
                return uri!=null && "content".equals(uri.getScheme()) && mime(uri).startsWith("image/");
            });
            ContentInfoCompat images=split.first;
            if(images!=null) {
                ClipData clip=images.getClip();
                for(int i=0;i<clip.getItemCount();i++)receive(clip.getItemAt(i).getUri(),images);
            }
            return split.second;
        });
    }

    private String mime(Uri uri) {
        String type=activity.getContentResolver().getType(uri);
        return type==null?"":type.toLowerCase(Locale.ROOT);
    }

    void pick(){
        activity.startActivityForResult(new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType("image/*"),PICK);
    }

    boolean pending(String text){return PENDING.matcher(text).find();}
    static String withoutPending(String text){return PENDING.matcher(text).replaceAll("");}
    static String alt(String name){
        String text=name.replaceAll("[\\[\\]()\\r\\n]+"," ").replaceAll("\\s+"," ").trim();
        return text.isEmpty()?"image":text.substring(0,Math.min(120,text.length()));
    }

    void receive(Uri uri,ContentInfoCompat grant) {
        if(uri==null || !"content".equals(uri.getScheme()))return;
        String type=mime(uri);
        if(!type.matches("image/(png|jpe?g|gif|webp|svg\\+xml)")){
            activity.toast(activity.getString(R.string.ext_unsupported));
            return;
        }
        String key="![Uploading image](#upload-"+UUID.randomUUID()+")";
        Editable value=editor.getText();
        int start=editor.getSelectionStart(),end=editor.getSelectionEnd();
        if(start<0 || end<0){start=value.length();end=start;}
        int left=Math.min(start,end),right=Math.max(start,end);
        String insert=(left>0 && value.charAt(left-1)!='\n'?"\n":"")+key
                +(right<value.length() && value.charAt(right)!='\n'?"\n":"");
        if(value.length()-(right-left)+insert.length()>4000){
            editor.setError(activity.getString(R.string.ext_too_long));return;
        }
        value.replace(left,right,insert);
        editor.setSelection(left+insert.length());
        // The content payload owns the temporary IME/clipboard read grant during an async upload.
        Upload upload=new Upload(uri,type,key,grant);
        Async.run(activity,upload::size,bytes -> {
            if(bytes<=LARGE){upload.send(false);return;}
            boolean canCompress=type.matches("image/(png|jpe?g|webp)");
            ArkDialogs.Platform ask=new ArkDialogs.Platform(activity);
            ask.setTitle(R.string.ext_large).setMessage(R.string.ext_large_hint)
                    .setPositiveButton(R.string.ext_original,(d,w) -> upload.send(false))
                    .setNegativeButton(R.string.cancel,(d,w) -> replace(key,""));
            if(canCompress)ask.setNeutralButton(R.string.ext_jpeg,(d,w) -> upload.send(true));
            android.app.AlertDialog dialog=ask.create();
            dialog.setOnCancelListener(d -> replace(key,""));
            dialog.show();
        },error -> {replace(key,"");activity.toastError(error);});
    }

    private void replace(String key,String result) {
        Editable text=editor.getText();
        int at=text.toString().indexOf(key);
        if(at<0)return;
        if (text.length()-key.length()+result.length()>4000) {
            text.replace(at,at+key.length(),"");
            editor.setError(activity.getString(R.string.ext_too_long));return;
        }
        text.replace(at,at+key.length(),result);
    }

    private final class Upload {
        final Uri uri;
        final String type,key;
        final ContentInfoCompat grant;
        Upload(Uri uri,String type,String key,ContentInfoCompat grant){
            this.uri=uri;this.type=type;this.key=key;this.grant=grant;
        }
        long size() {
            try(Cursor c=activity.getContentResolver().query(uri,new String[]{OpenableColumns.SIZE},null,null,null)){
                if(c!=null && c.moveToFirst() && !c.isNull(0))return c.getLong(0);
            }
            return 0;
        }
        void send(boolean compress) {
            Async.run(activity,() -> {
                String name=UnitImageUpload.fileName(activity,uri,type);
                JSONObject result=compress?jpeg(name):UnitImageUpload.upload(activity,null,uri,type,name);
                int id=result.optInt("id");
                if(id<=0) throw new IOException(activity.getString(R.string.session_attach_invalid));
                return "!["+alt(name)+"](/api/media/project/"+id+"/raw)";
            },result -> replace(key,result),error -> {replace(key,"");activity.toastError(error);});
        }
        private JSONObject jpeg(String name) throws Exception {
            BitmapFactory.Options bounds=new BitmapFactory.Options();bounds.inJustDecodeBounds=true;
            try(InputStream in=activity.getContentResolver().openInputStream(uri)){BitmapFactory.decodeStream(in,null,bounds);}
            int longest=Math.max(bounds.outWidth,bounds.outHeight);
            if(longest<=0)throw new IOException(activity.getString(R.string.share_image_unreadable));
            BitmapFactory.Options decode=new BitmapFactory.Options();
            decode.inSampleSize=1;
            while(longest/decode.inSampleSize>4800)decode.inSampleSize*=2;
            Bitmap source;
            try(InputStream in=activity.getContentResolver().openInputStream(uri)){source=BitmapFactory.decodeStream(in,null,decode);}
            if(source==null)throw new IOException(activity.getString(R.string.share_image_unreadable));
            float scale=Math.min(1f,3000f/Math.max(source.getWidth(),source.getHeight()));
            Bitmap white=Bitmap.createBitmap(Math.max(1,Math.round(source.getWidth()*scale)),Math.max(1,Math.round(source.getHeight()*scale)),Bitmap.Config.ARGB_8888);
            try{
                Canvas canvas=new Canvas(white);
                canvas.drawColor(Color.WHITE);
                canvas.drawBitmap(source,null,new Rect(0,0,white.getWidth(),white.getHeight()),new Paint(Paint.FILTER_BITMAP_FLAG));
                ByteArrayOutputStream out=new ByteArrayOutputStream();
                if(!white.compress(Bitmap.CompressFormat.JPEG,82,out))throw new IOException(activity.getString(R.string.share_image_unreadable));
                if(out.size()>12*1024*1024)throw new IOException(activity.getString(R.string.share_image_too_large));
                return activity.api.post("/api/media/project/upload",new JSONObject().put("filename",name.replaceFirst("\\.[^.]+$","")+".jpg")
                        .put("mime","image/jpeg").put("caption",name).put("data",Base64.encodeToString(out.toByteArray(),Base64.NO_WRAP)));
            }finally{white.recycle();source.recycle();}
        }
    }

    static void render(BaseActivity activity,LinearLayout parent,String input){
        Matcher matcher=IMAGE.matcher(input);
        int offset=0;
        while(matcher.find()){
            text(activity,parent,input.substring(offset,matcher.start()));
            String id=matcher.group(3)!=null?matcher.group(3):matcher.group(5);
            String href="/api/media/"+(matcher.group(4)==null?"":"project/")+id+"/raw";
            String url=activity.api.url(href),caption=matcher.group(1).isEmpty()?"image":matcher.group(1);
            View image;
            if(vector(caption)){
                android.widget.FrameLayout frame=new android.widget.FrameLayout(activity);
                frame.addView(vectorView(activity,url,false),Ui.lp(Ui.MATCH,Ui.MATCH));
                View touch=new View(activity);
                frame.addView(touch,Ui.lp(Ui.MATCH,Ui.MATCH));
                touch.setContentDescription(caption);
                Ui.clickable(touch,v -> activity.startActivity(MediaActivity.intent(activity,url,caption,"image")));
                MediaMenu.attach(activity,touch,url,caption,"image","media:"+id,true,
                        () -> activity.startActivity(MediaActivity.intent(activity,url,caption,"image")),null);
                image=frame;
            }else{
                ImageView thumb=new ImageView(activity);
                thumb.setContentDescription(caption);thumb.setScaleType(ImageView.ScaleType.FIT_CENTER);
                loadRaster(activity,url,caption,650,thumb);
                Ui.clickable(thumb,v -> activity.startActivity(MediaActivity.intent(activity,url,caption,"image")));
                MediaMenu.attach(activity,thumb,url,caption,"image","media:"+id,true,
                        () -> activity.startActivity(MediaActivity.intent(activity,url,caption,"image")),null);
                image=thumb;
            }
            image.setBackground(Ui.rounded(Ui.codeBg(activity),Ui.border(activity),activity,7));
            parent.addView(image,Ui.lp(Ui.MATCH,Ui.dp(activity,144)));
            offset=matcher.end();
        }
        text(activity,parent,input.substring(offset));
    }
    static boolean vector(String name){return name!=null && name.toLowerCase(Locale.ROOT).endsWith(".svg");}

    /** SVG is decoded in the platform's image context, with network, file access and scripts disabled. */
    static android.webkit.WebView vectorView(BaseActivity a,String url,boolean zoom){
        return vectorView(a,url,zoom,a.session==null?"":a.session.projectId);
    }

    static android.webkit.WebView vectorView(BaseActivity a,String url,boolean zoom,String projectId){
        String scope=(projectId==null||projectId.isEmpty())?(a.session==null?"":a.session.projectId):projectId;
        android.webkit.WebView view=new android.webkit.WebView(a);
        view.setContentDescription(a.getString(R.string.image));
        view.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        android.webkit.WebSettings settings=view.getSettings();
        settings.setAllowFileAccess(false);settings.setAllowContentAccess(false);
        settings.setBlockNetworkLoads(true);settings.setJavaScriptEnabled(false);
        settings.setBuiltInZoomControls(zoom);settings.setDisplayZoomControls(false);
        Async.run(a,() -> Images.bytes(a.api,url,scope),bytes -> {
            String image=Base64.encodeToString(bytes,Base64.NO_WRAP);
            String html="<!doctype html><meta name='viewport' content='width=device-width,initial-scale=1'>"
                    +"<meta http-equiv='Content-Security-Policy' content=\"default-src 'none'; img-src data:; style-src 'unsafe-inline'\">"
                    +"<style>html,body{width:100%;height:100%;margin:0}img{width:100%;height:100%;object-fit:contain}</style>"
                    +"<img src='data:image/svg+xml;base64,"+image+"'>";
            view.loadDataWithBaseURL(null,html,"text/html","utf-8",null);
        },a::toastError);
        return view;
    }

    static void loadRaster(BaseActivity a,String url,String name,int limit,ImageView image){
        loadRasterForProject(a,a.session==null?"":a.session.projectId,url,name,limit,image);
    }

    static void loadRasterForProject(BaseActivity a,String projectId,String url,String name,int limit,ImageView image){
        String scope=(projectId==null||projectId.isEmpty())?(a.session==null?"":a.session.projectId):projectId;
        String suffix=name==null?"":name.toLowerCase(Locale.ROOT);
        if(android.os.Build.VERSION.SDK_INT>=28 && (suffix.endsWith(".gif")||suffix.endsWith(".webp"))){
            Async.run(a,() -> android.graphics.ImageDecoder.decodeDrawable(
                    android.graphics.ImageDecoder.createSource(java.nio.ByteBuffer.wrap(Images.bytes(a.api,url,scope))),
                    (decoder,info,source) -> {
                        android.util.Size size=info.getSize();
                        float scale=Math.min(1f,(float)limit/Math.max(size.getWidth(),size.getHeight()));
                        decoder.setTargetSize(Math.max(1,Math.round(size.getWidth()*scale)),Math.max(1,Math.round(size.getHeight()*scale)));
                    }),drawable -> {
                image.setImageDrawable(drawable);
                if(drawable instanceof android.graphics.drawable.Animatable)((android.graphics.drawable.Animatable)drawable).start();
            },a::toastError);
        }else Images.loadForProject(a,a.api,a.session,scope,url,limit,image);
    }

    private static void text(BaseActivity activity,LinearLayout parent,String text){
        if(!text.isEmpty())parent.addView(MarkdownView.render(activity,text,href -> Links.open(activity,href)));
    }
}
