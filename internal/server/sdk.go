package server

import (
	"strconv"
	"strings"
)

func injectSDK(data []byte, key string) []byte {
	script := []byte(`<script>
(function(){
  const key = ` + strconv.Quote(key) + `;
  function queuePrompt(prompt){
    return fetch("/api/"+key+"/prompts",{method:"POST",headers:{"content-type":"application/json"},body:JSON.stringify({prompts:[prompt]})});
  }
  window.interplan = {key, queuePrompt};
  window.parent.postMessage({type:"interplan:ready"},"*");
})();
</script>`)
	lower := strings.ToLower(string(data))
	idx := strings.LastIndex(lower, "</body>")
	if idx < 0 {
		return append(data, script...)
	}
	out := make([]byte, 0, len(data)+len(script))
	out = append(out, data[:idx]...)
	out = append(out, script...)
	out = append(out, data[idx:]...)
	return out
}
