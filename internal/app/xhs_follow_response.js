(() => {
  if (!/^https:\/\/(?:www\.)?(?:rednote|xiaohongshu)\.com$/.test(location.origin)) return
  // The relation panel renders buttons without profile links. Associate only
  // rows it actually displays with the normal response to opening Following.
  const list = new Map()
  Object.defineProperty(document, '__myDouyinFollowingRows', {value:list})
  const selected = raw => {
    try {
      const u=new URL(raw,location.href)
      return u.protocol==='https:' && /^(?:[a-z0-9-]+\.)*(?:rednote|xiaohongshu)\.com$/i.test(u.hostname) &&
        u.pathname==='/api/sns/web/v1/user/followings/self'
    } catch { return false }
  }
  const collect = payload => {
    if (!payload || payload.success===false || (payload.code!=null && Number(payload.code)!==0)) return
    const data=payload.data
    const rows=Array.isArray(data)?data:(data?.users || data?.user_list || data?.userList || data?.followings || data?.list)
    if (!Array.isArray(rows)) return
    for (const item of rows.slice(0,128)) {
      const u=item.user_info || item.userInfo || item.user || item
      const id=u.user_id || u.userId || u.userid || u.id, name=u.nickname || u.nickName || u.nick_name
      const avatar=u.image || u.images || u.avatar || u.avatar_url || u.imageb
      if (typeof id!=='string' || !/^[a-f0-9]{24}$/i.test(id) || typeof name!=='string' || !name.trim()) continue
      if (list.size<256 || list.has(id)) list.set(id,{id,name:name.trim(),remark:typeof item.remark==='string'?item.remark.trim():'',avatar:typeof avatar==='string'?avatar:''})
    }
  }
  const xhrOpen=XMLHttpRequest.prototype.open
  XMLHttpRequest.prototype.open=function(method,url,...args) {
    if (selected(url)) this.addEventListener('load',()=>{
      try {if(this.status===200 && selected(this.responseURL)) collect(this.responseType==='json'?this.response:JSON.parse(this.responseText))} catch {}
    },{once:true})
    return xhrOpen.call(this,method,url,...args)
  }
  const fetchPage=window.fetch
  window.fetch=function(resource,...args){
    const result=fetchPage.call(this,resource,...args)
    if (selected(resource instanceof Request?resource.url:resource))
      result.then(r=>{if(r.ok && selected(r.url))return r.clone().json().then(collect)}).catch(()=>{})
    return result
  }
})()
