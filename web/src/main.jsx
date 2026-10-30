import React from 'react'
import { createRoot } from 'react-dom/client'
import { HashRouter, Routes, Route } from 'react-router-dom'
import App from './App'
import Home from './pages/Home'
import PetList from './pages/pet-list/PetList'
import Events from './pages/events/Events'
import PetDetail from './pages/PetDetail'
import EggList from './pages/eggs/EggList'

// 首屏只保留宠物/事件/精灵蛋;地图、陨石、PVP、调试按路由懒加载,
// OpenSeadragon 等重依赖只在真正进入对应页面时下载。
const MapPage = React.lazy(() => import('./pages/map/MapPage'))
const Meteor = React.lazy(() => import('./pages/meteor/Meteor'))
const Pvp = React.lazy(() => import('./pages/pvp/Pvp'))
const Debug = React.lazy(() => import('./pages/Debug'))
// 样式按「基础 → 壳 → 共用面板/部件 → 各页」顺序引入(同名选择器的层叠顺序有意义)。
import './styles/base.css'
import './styles/shell.css'
import './styles/home.css'
import './styles/panel.css'
import './styles/pet.css'
import './styles/list.css'
import './styles/events.css'
import './styles/eggs.css'
import './styles/detail.css'
import './styles/map.css'
import './styles/meteor.css'
import './styles/pvp.css'
import './styles/debug.css'

createRoot(document.getElementById('root')).render(
  <React.StrictMode>
    <HashRouter>
      <Routes>
        <Route element={<App />}>
          <Route index element={<Home />} />
          <Route path="home" element={<Home />} />
          <Route path="pets" element={<PetList />} />
          <Route path="pets/:gid" element={<PetDetail />} />
          <Route path="events" element={<Events />} />
          <Route path="eggs" element={<EggList />} />
        <Route path="map" element={<MapPage />} />
        <Route path="meteor" element={<Meteor />} />
        <Route path="pvp" element={<Pvp />} />
        <Route path="debug" element={<Debug />} />
        </Route>
      </Routes>
    </HashRouter>
  </React.StrictMode>
)
