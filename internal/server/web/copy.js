// /setup page: Copy button for the Linux install command
document.getElementById("copy").onclick = function () {
  var el = document.getElementById("cmd"), b = this;
  var sel = function () { var r = document.createRange(); r.selectNodeContents(el); getSelection().removeAllRanges(); getSelection().addRange(r); document.execCommand("copy"); };
  (navigator.clipboard ? navigator.clipboard.writeText(el.textContent) : Promise.reject()).catch(sel);
  b.textContent = "Copied";
};
