var u=Object.create;var x=Object.defineProperty;var v=Object.getOwnPropertyDescriptor;var T=Object.getOwnPropertyNames;var d=Object.getPrototypeOf,j=Object.prototype.hasOwnProperty;var _=(t,r)=>()=>(r||t((r={exports:{}}).exports,r),r.exports);var a=(t,r,s,l)=>{if(r&&typeof r=="object"||typeof r=="function")for(let e of T(r))!j.call(t,e)&&e!==s&&x(t,e,{get:()=>r[e],enumerable:!(l=v(r,e))||l.enumerable});return t};var f=(t,r,s)=>(s=t!=null?u(d(t)):{},a(r||!t||!t.__esModule?x(s,"default",{value:t,enumerable:!0}):s,t));var n=_(o=>{"use strict";var i=Symbol.for("react.transitional.element"),p=Symbol.for("react.fragment");function k(t,r,s){var l=null;if(s!==void 0&&(l=""+s),r.key!==void 0&&(l=""+r.key),"key"in r){s={};for(var e in r)e!=="key"&&(s[e]=r[e])}else s=r;return r=s.ref,{$$typeof:i,type:t,key:l,ref:r!==void 0?r:null,props:s}}o.Fragment=p;o.jsx=k;o.jsxs=k});var E=f(n()),P=E.default,{Fragment:R,jsx:S,jsxs:C}=E.default;export{R as Fragment,P as default,S as jsx,C as jsxs};
/*! Bundled license information:

react/cjs/react-jsx-runtime.production.js:
  (**
   * @license React
   * react-jsx-runtime.production.js
   *
   * Copyright (c) Meta Platforms, Inc. and affiliates.
   *
   * This source code is licensed under the MIT license found in the
   * LICENSE file in the root directory of this source tree.
   *)
*/
